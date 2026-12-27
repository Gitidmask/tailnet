package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	blockedTargetMessage = "target address is not allowed"
	defaultDialTimeout   = 30 * time.Second
	shutdownTimeout      = 5 * time.Second
	readHeaderTimeout    = 30 * time.Second
)

type Plan struct {
	AddrPort     netip.AddrPort
	ViaTailscale bool
}

type Dialer interface {
	Plan(ctx context.Context, network, addr string) (Plan, error)
	DialResolved(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error)
}

type Status struct {
	Listening bool   `json:"listening"`
	Address   string `json:"address"`
	Error     string `json:"error"`
}

type Server struct {
	dialer      Dialer
	logger      *log.Logger
	dialTimeout time.Duration
	allowPublic atomic.Bool

	opMu sync.Mutex
	mu   sync.Mutex

	wanted     bool
	listening  bool
	listener   net.Listener
	httpServer *http.Server
	address    string
	listenErr  string
	tracker    *connTracker
}

func New(dialer Dialer, allowPublic bool, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	server := &Server{
		dialer:      dialer,
		logger:      logger,
		dialTimeout: defaultDialTimeout,
	}
	server.allowPublic.Store(allowPublic)
	return server
}

func (s *Server) SetAllowPublic(value bool) {
	s.allowPublic.Store(value)
}

func (s *Server) Start(address string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	s.wanted = true
	srv, listener, tracker := s.detachLocked()
	s.mu.Unlock()
	shutdownDetached(srv, listener, tracker)

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.wanted {
		return nil
	}
	return s.startLocked(address)
}

func (s *Server) Stop() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	s.wanted = false
	srv, listener, tracker := s.detachLocked()
	s.mu.Unlock()
	shutdownDetached(srv, listener, tracker)
	return nil
}

func (s *Server) Rebind(address string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if !s.wanted {
		s.mu.Unlock()
		return nil
	}
	srv, listener, tracker := s.detachLocked()
	s.mu.Unlock()
	shutdownDetached(srv, listener, tracker)

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.wanted {
		return nil
	}
	return s.startLocked(address)
}

func (s *Server) startLocked(address string) error {
	s.address = address
	s.listenErr = ""
	tracker := newConnTracker()
	rawListener, err := net.Listen("tcp", address)
	if err != nil {
		s.listening = false
		s.listener = nil
		s.httpServer = nil
		s.tracker = nil
		s.listenErr = err.Error()
		s.logf("proxy: listen %s: %v", address, err)
		return fmt.Errorf("listen %s: %w", address, err)
	}
	listener := &trackingListener{Listener: rawListener, tracker: tracker}
	httpServer := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       2 * time.Minute,
	}
	s.listener = listener
	s.tracker = tracker
	s.httpServer = httpServer
	s.listening = true

	go func() {
		err := httpServer.Serve(listener)
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return
		}
		s.mu.Lock()
		current := s.httpServer == httpServer
		if current {
			s.listening = false
			s.httpServer = nil
			s.listener = nil
			s.tracker = nil
			s.listenErr = err.Error()
		}
		s.mu.Unlock()
		if current {
			s.logf("proxy: serve %s: %v", address, err)
		}
	}()
	return nil
}

func (s *Server) detachLocked() (*http.Server, net.Listener, *connTracker) {
	srv := s.httpServer
	listener := s.listener
	tracker := s.tracker
	s.listening = false
	s.httpServer = nil
	s.listener = nil
	s.tracker = nil
	s.listenErr = ""
	return srv, listener, tracker
}

func shutdownDetached(srv *http.Server, listener net.Listener, tracker *connTracker) {
	if listener != nil {
		_ = listener.Close()
	}
	if tracker != nil {
		tracker.CloseAll()
	}
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
}

func (s *Server) Status(fallbackAddress string) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	address := s.address
	if (!s.listening && fallbackAddress != "") || address == "" {
		address = fallbackAddress
	}
	return Status{
		Listening: s.listening,
		Address:   address,
		Error:     s.listenErr,
	}
}

func (s *Server) ListenAddress() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return s.listener.Addr().String()
	}
	return s.address
}

func (s *Server) dialResolved(ctx context.Context, network string, address netip.AddrPort) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, s.dialTimeout)
	defer cancel()
	return s.dialer.DialResolved(dialCtx, network, address)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
		return
	}
	s.handleHTTP(w, r)
}

type target struct {
	host    string
	port    int
	address string
	scheme  string
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	rawTarget := connectRawTarget(r)
	target, err := parseConnectTarget(r)
	if err != nil {
		s.logf("proxy: invalid CONNECT target=%s: %v", safeTargetForLog(rawTarget), err)
		http.Error(w, "invalid CONNECT target", http.StatusBadRequest)
		return
	}
	plan, status, message, err := s.authorize(r.Context(), target)
	if err != nil {
		s.logf("proxy: CONNECT plan failed target=%s: %v", target.address, err)
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		return
	}
	if status != 0 {
		s.logf("proxy: deny CONNECT target=%s: %s", target.address, message)
		http.Error(w, message, status)
		return
	}
	upstream, err := s.dialResolved(r.Context(), "tcp", plan.AddrPort)
	if err != nil {
		s.logf("proxy: CONNECT upstream failed target=%s: %v", target.address, err)
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()
		s.logf("proxy: CONNECT hijack unsupported target=%s", target.address)
		http.Error(w, "upstream request failed", http.StatusInternalServerError)
		return
	}
	clientConn, rw, err := hijacker.Hijack()
	if err != nil {
		_ = upstream.Close()
		s.logf("proxy: CONNECT hijack failed target=%s: %v", target.address, err)
		return
	}
	_ = clientConn.SetDeadline(time.Time{})
	defer clientConn.Close()
	defer upstream.Close()

	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		s.logf("proxy: CONNECT response failed target=%s: %v", target.address, err)
		return
	}
	if err := rw.Flush(); err != nil {
		s.logf("proxy: CONNECT response flush failed target=%s: %v", target.address, err)
		return
	}
	if buffered := rw.Reader.Buffered(); buffered > 0 {
		data, err := rw.Reader.Peek(buffered)
		if err != nil {
			s.logf("proxy: CONNECT buffered read failed target=%s: %v", target.address, err)
			return
		}
		if _, err := upstream.Write(data); err != nil {
			s.logf("proxy: CONNECT buffered replay failed target=%s: %v", target.address, err)
			return
		}
		if _, err := rw.Reader.Discard(buffered); err != nil {
			s.logf("proxy: CONNECT buffered discard failed target=%s: %v", target.address, err)
			return
		}
	}
	tunnel(clientConn, upstream)
}

func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	rawTarget := httpRawTarget(r)
	target, err := parseHTTPTarget(r)
	if err != nil {
		s.logf("proxy: invalid HTTP target=%s: %v", safeTargetForLog(rawTarget), err)
		http.Error(w, "invalid target", http.StatusBadRequest)
		return
	}
	plan, status, message, err := s.authorize(r.Context(), target)
	if err != nil {
		s.logf("proxy: HTTP plan failed target=%s: %v", target.address, err)
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		return
	}
	if status != 0 {
		s.logf("proxy: deny HTTP target=%s: %s", target.address, message)
		http.Error(w, message, status)
		return
	}

	transport := &http.Transport{
		Proxy:               nil,
		DisableCompression:  true,
		ForceAttemptHTTP2:   false,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return s.dialResolved(ctx, network, plan.AddrPort)
		},
	}
	defer transport.CloseIdleConnections()

	proxy := &httputil.ReverseProxy{
		Transport:     transport,
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = target.scheme
			pr.Out.URL.Host = target.address
			pr.Out.URL.User = nil
			pr.Out.Host = pr.In.Host
			pr.Out.Header.Del("Proxy-Connection")
			pr.Out.Header.Del("Proxy-Authorization")
		},
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, err error) {
			s.logf("proxy: HTTP upstream failed target=%s: %v", target.address, err)
			http.Error(rw, "upstream request failed", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

func (s *Server) authorize(ctx context.Context, target target) (Plan, int, string, error) {
	if addr, err := netip.ParseAddr(target.host); err == nil && isBlockedAddress(addr) {
		return Plan{}, http.StatusForbidden, blockedTargetMessage, nil
	}
	plan, err := s.dialer.Plan(ctx, "tcp", target.address)
	if err != nil {
		return Plan{}, http.StatusBadGateway, "", fmt.Errorf("plan target %s: %w", target.address, err)
	}
	if !plan.AddrPort.IsValid() || plan.AddrPort.Port() == 0 {
		return Plan{}, http.StatusBadGateway, "", fmt.Errorf("plan target %s returned invalid address", target.address)
	}
	if allowed, reason := decideTarget(target.host, plan, s.allowPublic.Load()); !allowed {
		return plan, http.StatusForbidden, reason, nil
	}
	return plan, 0, "", nil
}

func decideTarget(host string, plan Plan, allowPublic bool) (bool, string) {
	if addr, err := netip.ParseAddr(host); err == nil && isBlockedAddress(addr) {
		return false, blockedTargetMessage
	}
	if !plan.AddrPort.IsValid() || isBlockedAddress(plan.AddrPort.Addr()) {
		return false, blockedTargetMessage
	}
	if plan.ViaTailscale || allowPublic {
		return true, ""
	}
	return false, "target not in tailnet"
}

func isBlockedAddress(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsUnspecified() ||
		addr.IsMulticast() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast()
}

func parseConnectTarget(r *http.Request) (target, error) {
	raw := connectRawTarget(r)
	if raw == "" || strings.TrimSpace(raw) != raw ||
		strings.Contains(raw, "://") || strings.ContainsAny(raw, "/?#@") {
		return target{}, errors.New("CONNECT target must be host[:port]")
	}
	host, port, address, err := parseHostPort(raw, 443)
	if err != nil {
		return target{}, err
	}
	return target{host: host, port: port, address: address}, nil
}

func connectRawTarget(r *http.Request) string {
	if r.RequestURI != "" {
		return r.RequestURI
	}
	if r.Host != "" {
		return r.Host
	}
	if r.URL != nil {
		return r.URL.Host
	}
	return ""
}

func httpRawTarget(r *http.Request) string {
	if r.URL != nil && r.URL.Host != "" {
		return r.URL.Host
	}
	return r.Host
}

func parseHTTPTarget(r *http.Request) (target, error) {
	if r.URL == nil || !r.URL.IsAbs() || r.URL.Opaque != "" {
		return target{}, errors.New("proxy requests must use an absolute URL")
	}
	scheme := strings.ToLower(r.URL.Scheme)
	upstreamScheme := ""
	defaultPort := 0
	switch scheme {
	case "http", "ws":
		upstreamScheme = "http"
		defaultPort = 80
	case "https", "wss":
		upstreamScheme = "https"
		defaultPort = 443
	default:
		return target{}, fmt.Errorf("unsupported URL scheme %q", r.URL.Scheme)
	}
	if r.URL.Host == "" {
		return target{}, errors.New("absolute URL has no host")
	}
	host, port, address, err := parseHostPort(r.URL.Host, defaultPort)
	if err != nil {
		return target{}, err
	}
	return target{host: host, port: port, address: address, scheme: upstreamScheme}, nil
}

func parseHostPort(hostport string, defaultPort int) (host string, port int, address string, err error) {
	if hostport == "" || strings.TrimSpace(hostport) != hostport || strings.HasSuffix(hostport, ":") {
		return "", 0, "", errors.New("invalid host:port")
	}
	parsed, err := url.Parse("//" + hostport)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", 0, "", fmt.Errorf("invalid host:port %q", hostport)
	}
	host = parsed.Hostname()
	if host == "" {
		return "", 0, "", errors.New("host is required")
	}
	portText := parsed.Port()
	if portText == "" {
		if defaultPort <= 0 {
			return "", 0, "", errors.New("port is required")
		}
		port = defaultPort
	} else {
		if strings.IndexFunc(portText, func(r rune) bool { return r < '0' || r > '9' }) != -1 {
			return "", 0, "", errors.New("port must be numeric")
		}
		port, err = strconv.Atoi(portText)
		if err != nil || port < 1 || port > 65535 {
			return "", 0, "", errors.New("port must be between 1 and 65535")
		}
	}
	return host, port, net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func safeTargetForLog(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		raw = raw[at+1:]
	}
	if cut := strings.IndexAny(raw, "/?#"); cut >= 0 {
		raw = raw[:cut]
	}
	if len(raw) > 255 {
		raw = raw[:255]
	}
	return raw
}

func tunnel(clientConn, upstream net.Conn) {
	done := make(chan error, 2)
	copyDirection := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if err == nil {
			closeWrite(dst)
		}
		done <- err
	}
	go copyDirection(upstream, clientConn)
	go copyDirection(clientConn, upstream)

	firstErr := <-done
	if firstErr != nil {
		_ = clientConn.Close()
		_ = upstream.Close()
	}
	<-done
	_ = clientConn.Close()
	_ = upstream.Close()
}

func closeWrite(conn net.Conn) {
	if writer, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = writer.CloseWrite()
	}
}

func (s *Server) logf(format string, args ...any) {
	if s.logger != nil {
		s.logger.Printf(format, args...)
	}
}

type connTracker struct {
	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

func newConnTracker() *connTracker {
	return &connTracker{conns: make(map[net.Conn]struct{})}
}

func (t *connTracker) add(conn net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		_ = conn.Close()
		return false
	}
	t.conns[conn] = struct{}{}
	return true
}

func (t *connTracker) remove(conn net.Conn) {
	t.mu.Lock()
	delete(t.conns, conn)
	t.mu.Unlock()
}

func (t *connTracker) CloseAll() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	conns := make([]net.Conn, 0, len(t.conns))
	for conn := range t.conns {
		conns = append(conns, conn)
	}
	t.conns = make(map[net.Conn]struct{})
	t.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

type trackingListener struct {
	net.Listener
	tracker *connTracker
}

func (l *trackingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if !l.tracker.add(conn) {
		return nil, net.ErrClosed
	}
	return &trackedConn{Conn: conn, tracker: l.tracker}, nil
}

type trackedConn struct {
	net.Conn
	tracker   *connTracker
	closeOnce sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.closeOnce.Do(func() { c.tracker.remove(c) })
	return err
}

func (c *trackedConn) CloseWrite() error {
	if writer, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return writer.CloseWrite()
	}
	return nil
}
