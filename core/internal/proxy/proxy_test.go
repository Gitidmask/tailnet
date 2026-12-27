package proxy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeDialer struct {
	mu        sync.Mutex
	planFn    func(ctx context.Context, network, addr string) (Plan, error)
	dialFn    func(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error)
	planCalls []string
	dialCalls []string
}

func (f *fakeDialer) Plan(ctx context.Context, network, addr string) (Plan, error) {
	f.mu.Lock()
	f.planCalls = append(f.planCalls, network+" "+addr)
	f.mu.Unlock()
	if f.planFn == nil {
		return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.10:80"), ViaTailscale: true}, nil
	}
	return f.planFn(ctx, network, addr)
}

func (f *fakeDialer) DialResolved(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error) {
	f.mu.Lock()
	f.dialCalls = append(f.dialCalls, network+" "+addr.String())
	f.mu.Unlock()
	if f.dialFn == nil {
		return nil, errors.New("unexpected dial")
	}
	return f.dialFn(ctx, network, addr)
}

func (f *fakeDialer) records() (plans, dials []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.planCalls...), append([]string(nil), f.dialCalls...)
}

func newTestProxy(t *testing.T, dialer Dialer, allowPublic bool, logger *log.Logger) *Server {
	t.Helper()
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	server := New(dialer, allowPublic, logger)
	if err := server.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("proxy.Start() = %v", err)
	}
	t.Cleanup(func() { _ = server.Stop() })
	return server
}

func clientForProxy(t *testing.T, server *Server) *http.Client {
	t.Helper()
	proxyURL, err := url.Parse("http://" + server.ListenAddress())
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: true,
		ForceAttemptHTTP2: false,
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func TestDecideTargetPolicy(t *testing.T) {
	tests := []struct {
		name        string
		host        string
		plan        Plan
		allowPublic bool
		wantAllow   bool
		wantReason  string
	}{
		{
			name:      "tailnet address",
			host:      "peer.tailnet.ts.net",
			plan:      Plan{AddrPort: netip.MustParseAddrPort("100.64.1.10:443"), ViaTailscale: true},
			wantAllow: true,
		},
		{
			name:      "subnet route",
			host:      "device.lan",
			plan:      Plan{AddrPort: netip.MustParseAddrPort("192.168.1.10:80"), ViaTailscale: true},
			wantAllow: true,
		},
		{
			name:       "public denied by default",
			host:       "example.com",
			plan:       Plan{AddrPort: netip.MustParseAddrPort("203.0.113.5:80"), ViaTailscale: false},
			wantReason: "target not in tailnet",
		},
		{
			name:        "public allowed explicitly",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("203.0.113.5:80"), ViaTailscale: false},
			allowPublic: true,
			wantAllow:   true,
		},
		{
			name:       "loopback blocked even in tailscale plan",
			host:       "example.com",
			plan:       Plan{AddrPort: netip.MustParseAddrPort("127.0.0.1:80"), ViaTailscale: true},
			wantReason: blockedTargetMessage,
		},
		{
			name:        "loopback literal blocked even with allowPublic",
			host:        "127.0.0.1",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("203.0.113.5:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
		{
			name:        "unspecified blocked",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("0.0.0.0:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
		{
			name:        "multicast blocked",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("224.0.0.1:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
		{
			name:        "IPv6 link-local blocked",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("[fe80::1]:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
		{
			name:        "IPv4 link-local blocked",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("169.254.1.1:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
		{
			name:        "IPv4-mapped loopback blocked",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("[::ffff:127.0.0.1]:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
		{
			name:        "IPv6 multicast blocked",
			host:        "example.com",
			plan:        Plan{AddrPort: netip.MustParseAddrPort("[ff02::1]:80"), ViaTailscale: true},
			allowPublic: true,
			wantReason:  blockedTargetMessage,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			allowed, reason := decideTarget(test.host, test.plan, test.allowPublic)
			if allowed != test.wantAllow {
				t.Fatalf("decideTarget() allowed = %v, want %v (reason %q)", allowed, test.wantAllow, reason)
			}
			if reason != test.wantReason {
				t.Fatalf("decideTarget() reason = %q, want %q", reason, test.wantReason)
			}
		})
	}
}

func TestPlainHTTPForwardingStripsProxyHeadersAndKeepsHost(t *testing.T) {
	type seen struct {
		host            string
		proxyConnection string
		proxyAuth       string
		xForwardedFor   string
		forwarded       string
		query           string
		path            string
	}
	seenCh := make(chan seen, 1)
	helloHits := atomic.Int32{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://example.test/hello", http.StatusFound)
			return
		}
		helloHits.Add(1)
		seenCh <- seen{
			host:            r.Host,
			proxyConnection: r.Header.Get("Proxy-Connection"),
			proxyAuth:       r.Header.Get("Proxy-Authorization"),
			xForwardedFor:   r.Header.Get("X-Forwarded-For"),
			forwarded:       r.Header.Get("Forwarded"),
			query:           r.URL.RawQuery,
			path:            r.URL.Path,
		}
		w.Header().Set("X-Upstream", "yes")
		_, _ = io.WriteString(w, "hello-from-upstream")
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)

	dialer := &fakeDialer{dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, upstreamURL.Host)
	}}
	server := newTestProxy(t, dialer, false, nil)
	client := clientForProxy(t, server)

	req, err := http.NewRequest(http.MethodGet, "http://example.test:8080/hello?x=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Proxy-Connection", "keep-alive")
	req.Header.Set("Proxy-Authorization", "Basic dXNlcjpzZWNyZXQ=")
	req.Header.Set("X-Forwarded-For", "203.0.113.99")
	req.Header.Set("Forwarded", "for=203.0.113.99")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do() = %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "hello-from-upstream" {
		t.Fatalf("upstream response = %d %q", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Upstream") != "yes" {
		t.Fatalf("upstream response header missing: %v", resp.Header)
	}
	got := <-seenCh
	if got.host != "example.test:8080" || got.proxyConnection != "" || got.proxyAuth != "" {
		t.Fatalf("upstream saw host=%q proxyConnection=%q proxyAuth=%q", got.host, got.proxyConnection, got.proxyAuth)
	}
	if got.xForwardedFor != "" || got.forwarded != "" {
		t.Fatalf("upstream saw forwarded headers: X-Forwarded-For=%q Forwarded=%q", got.xForwardedFor, got.forwarded)
	}
	if got.path != "/hello" || got.query != "x=1" {
		t.Fatalf("upstream saw path=%q query=%q", got.path, got.query)
	}
	plans, _ := dialer.records()
	if len(plans) != 1 || plans[0] != "tcp example.test:8080" {
		t.Fatalf("plan calls = %v", plans)
	}

	noRedirectClient := &http.Client{
		Transport: client.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err = noRedirectClient.Get("http://example.test/redirect")
	if err != nil {
		t.Fatalf("redirect request = %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "http://example.test/hello" {
		t.Fatalf("redirect response = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if helloHits.Load() != 1 {
		t.Fatalf("proxy followed redirect; hello handler hits = %d", helloHits.Load())
	}
}

func TestOriginFormHTTPRequestIsRejected(t *testing.T) {
	dialer := &fakeDialer{}
	server := newTestProxy(t, dialer, true, nil)
	conn, err := net.DialTimeout("tcp", server.ListenAddress(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, "GET /origin-form HTTP/1.1\r\nHost: example.test\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("origin-form status = %d, want 400", resp.StatusCode)
	}
	plans, dials := dialer.records()
	if len(plans) != 0 || len(dials) != 0 {
		t.Fatalf("origin-form reached dialer: plans=%v dials=%v", plans, dials)
	}
}

func TestPlainHTTPPolicyDenialAndAllowPublicToggle(t *testing.T) {
	upstreamHits := atomic.Int32{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.20:80"), ViaTailscale: false}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstreamURL.Host)
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	client := clientForProxy(t, server)

	resp, err := client.Get("http://public.example/")
	if err != nil {
		t.Fatalf("denied request = %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "target not in tailnet") {
		t.Fatalf("denied response = %d %q", resp.StatusCode, body)
	}
	if upstreamHits.Load() != 0 {
		t.Fatal("policy-denied request reached upstream")
	}
	_, dials := dialer.records()
	if len(dials) != 0 {
		t.Fatalf("policy-denied request dialed: %v", dials)
	}

	server.SetAllowPublic(true)
	resp, err = client.Get("http://public.example/")
	if err != nil {
		t.Fatalf("allowed request = %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("allowed response = %d %q", resp.StatusCode, body)
	}
	if upstreamHits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1", upstreamHits.Load())
	}

	resp, err = client.Get("http://127.0.0.1:" + upstreamURL.Port() + "/")
	if err != nil {
		t.Fatalf("loopback request = %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("loopback response = %d %q, want 403", resp.StatusCode, body)
	}
}

func TestConnectTunnelHalfClose(t *testing.T) {
	echoListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoListener.Close()
	echoErr := make(chan error, 1)
	go func() {
		conn, err := echoListener.Accept()
		if err != nil {
			echoErr <- err
			return
		}
		defer conn.Close()
		data, err := io.ReadAll(conn)
		if err != nil {
			echoErr <- err
			return
		}
		if string(data) != "hello" {
			echoErr <- fmt.Errorf("echo read %q, want hello", data)
			return
		}
		_, err = conn.Write([]byte("world"))
		echoErr <- err
	}()

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.30:443"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, echoListener.Addr().String())
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	conn, err := net.DialTimeout("tcp", server.ListenAddress(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintf(conn, "CONNECT example.test:443 HTTP/1.1\r\nHost: example.test:443\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if statusLine != "HTTP/1.1 200 Connection Established\r\n" {
		t.Fatalf("CONNECT status = %q", statusLine)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		t.Fatal("client connection is not *net.TCPConn")
	}
	if err := tcpConn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(response) != "world" {
		t.Fatalf("tunnel response = %q, want world", response)
	}
	if err := <-echoErr; err != nil {
		t.Fatalf("echo server = %v", err)
	}
}

func TestConnectDefaultsTo443AndReplaysBufferedBytes(t *testing.T) {
	upstream, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	received := make(chan string, 1)
	upstreamErr := make(chan error, 1)
	go func() {
		conn, err := upstream.Accept()
		if err != nil {
			upstreamErr <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 5)
		if _, err := io.ReadFull(conn, buf); err != nil {
			upstreamErr <- err
			return
		}
		received <- string(buf)
		_, err = conn.Write([]byte("world"))
		upstreamErr <- err
	}()

	var plannedAddr string
	dialer := &fakeDialer{
		planFn: func(_ context.Context, _ string, addr string) (Plan, error) {
			plannedAddr = addr
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.31:443"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstream.Addr().String())
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	conn, err := net.DialTimeout("tcp", server.ListenAddress(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, "CONNECT example.test HTTP/1.1\r\nHost: example.test\r\n\r\nhello"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if statusLine != "HTTP/1.1 200 Connection Established\r\n" {
		t.Fatalf("CONNECT default-port status = %q", statusLine)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	response := make([]byte, 5)
	if _, err := io.ReadFull(reader, response); err != nil {
		t.Fatalf("read tunnel response: %v", err)
	}
	if string(response) != "world" {
		t.Fatalf("tunnel response = %q, want world", response)
	}
	if plannedAddr != "example.test:443" {
		t.Fatalf("plan addr = %q, want example.test:443", plannedAddr)
	}
	select {
	case got := <-received:
		if got != "hello" {
			t.Fatalf("upstream buffered bytes = %q, want hello", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upstream did not receive bytes buffered with CONNECT request")
	}
	if err := <-upstreamErr; err != nil {
		t.Fatalf("upstream = %v", err)
	}
}

func TestConnectErrorsAndPolicy(t *testing.T) {
	t.Run("invalid target", func(t *testing.T) {
		dialer := &fakeDialer{}
		server := newTestProxy(t, dialer, true, nil)
		code, body := rawConnect(t, server.ListenAddress(), "example.test:0")
		if code != http.StatusBadRequest || !strings.Contains(body, "invalid CONNECT target") {
			t.Fatalf("CONNECT invalid = %d %q", code, body)
		}
	})

	t.Run("loopback blocked", func(t *testing.T) {
		dialer := &fakeDialer{}
		server := newTestProxy(t, dialer, true, nil)
		code, _ := rawConnect(t, server.ListenAddress(), "127.0.0.1:443")
		if code != http.StatusForbidden {
			t.Fatalf("CONNECT loopback = %d, want 403", code)
		}
		plans, _ := dialer.records()
		if len(plans) != 0 {
			t.Fatalf("blocked loopback was planned: %v", plans)
		}
	})

	t.Run("not in tailnet", func(t *testing.T) {
		dialer := &fakeDialer{planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.40:443"), ViaTailscale: false}, nil
		}}
		server := newTestProxy(t, dialer, false, nil)
		code, body := rawConnect(t, server.ListenAddress(), "example.test:443")
		if code != http.StatusForbidden || !strings.Contains(body, "target not in tailnet") {
			t.Fatalf("CONNECT policy = %d %q", code, body)
		}
	})

	t.Run("dial failure", func(t *testing.T) {
		dialer := &fakeDialer{
			planFn: func(context.Context, string, string) (Plan, error) {
				return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.41:443"), ViaTailscale: true}, nil
			},
			dialFn: func(context.Context, string, netip.AddrPort) (net.Conn, error) {
				return nil, errors.New("connect refused")
			},
		}
		var logs bytes.Buffer
		server := newTestProxy(t, dialer, false, log.New(&logs, "", 0))
		code, _ := rawConnect(t, server.ListenAddress(), "example.test:443")
		if code != http.StatusBadGateway {
			t.Fatalf("CONNECT dial failure = %d, want 502", code)
		}
		if !strings.Contains(logs.String(), "example.test:443") {
			t.Fatalf("dial failure log missing target: %q", logs.String())
		}
	})
}

func rawConnect(t *testing.T, proxyAddr, target string) (statusCode int, body string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", proxyAddr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target, target); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(statusLine)
	if len(fields) < 2 {
		t.Fatalf("bad status line %q", statusLine)
	}
	if _, err := fmt.Sscanf(fields[1], "%d", &statusCode); err != nil {
		t.Fatalf("parse status %q: %v", statusLine, err)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	if statusCode == http.StatusOK {
		return statusCode, ""
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return statusCode, string(data)
}

func TestWebSocketUpgradePassthrough(t *testing.T) {
	upstream, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	headersCh := make(chan http.Header, 1)
	go func() {
		conn, err := upstream.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		headersCh <- req.Header.Clone()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: testproto\r\n\r\n")
		buf := make([]byte, 4)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return
		}
		_, _ = conn.Write(buf)
		_, _ = io.WriteString(conn, "done")
	}()

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.50:80"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstream.Addr().String())
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	conn, err := net.DialTimeout("tcp", server.ListenAddress(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = fmt.Fprintf(conn, "GET http://example.test/ws HTTP/1.1\r\nHost: example.test\r\nConnection: Upgrade\r\nUpgrade: testproto\r\nProxy-Connection: keep-alive\r\n\r\n")
	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statusLine, " 101 ") {
		t.Fatalf("upgrade status = %q", statusLine)
	}
	sawUpgrade := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
		if strings.EqualFold(strings.TrimSpace(line), "Upgrade: testproto") {
			sawUpgrade = true
		}
	}
	if !sawUpgrade {
		t.Fatal("101 response missing Upgrade header")
	}
	select {
	case headers := <-headersCh:
		if headers.Get("Upgrade") != "testproto" || headers.Get("Proxy-Connection") != "" || headers.Get("Connection") == "" {
			t.Fatalf("upstream upgrade headers = %v", headers)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upstream did not receive upgrade request")
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(reader, echo); err != nil {
		t.Fatal(err)
	}
	if string(echo) != "ping" {
		t.Fatalf("upgrade echo = %q, want ping", echo)
	}
	done, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(done) != "done" {
		t.Fatalf("upgrade final bytes = %q, want done", done)
	}
}

func TestSSEStreamingIsFlushed(t *testing.T) {
	firstFlushed := make(chan struct{})
	releaseSecond := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSecond) }) }
	defer release()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: one\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		close(firstFlushed)
		<-releaseSecond
		_, _ = io.WriteString(w, "data: two\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.60:80"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstreamURL.Host)
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	client := clientForProxy(t, server)

	type response struct {
		resp *http.Response
		err  error
	}
	respCh := make(chan response, 1)
	go func() {
		resp, err := client.Get("http://example.test/sse")
		respCh <- response{resp: resp, err: err}
	}()
	var resp *http.Response
	select {
	case got := <-respCh:
		if got.err != nil {
			t.Fatalf("SSE request = %v", got.err)
		}
		resp = got.resp
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE response headers")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", resp.StatusCode)
	}
	<-firstFlushed
	reader := bufio.NewReader(resp.Body)

	firstChunk := make(chan string, 1)
	firstErr := make(chan error, 1)
	go func() {
		line, err := reader.ReadString('\n')
		if err != nil {
			firstErr <- err
			return
		}
		firstChunk <- line
	}()
	select {
	case line := <-firstChunk:
		if line != "data: one\n" {
			t.Fatalf("first SSE line = %q", line)
		}
	case err := <-firstErr:
		t.Fatalf("first SSE read = %v", err)
	case <-time.After(2 * time.Second):
		release()
		t.Fatal("first SSE event was buffered by proxy")
	}
	release()
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rest), "data: two") {
		t.Fatalf("remaining SSE body = %q", rest)
	}
}

func TestProxyStartStopRebindAndStatus(t *testing.T) {
	dialer := &fakeDialer{}
	server := New(dialer, false, log.New(io.Discard, "", 0))
	if err := server.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	oldAddr := server.ListenAddress()
	status := server.Status("127.0.0.1:7891")
	if !status.Listening || status.Address != "127.0.0.1:0" || status.Error != "" {
		t.Fatalf("Status(listening) = %+v", status)
	}
	rebindAddr := freeTCPAddr(t)
	if err := server.Rebind(rebindAddr); err != nil {
		t.Fatalf("Rebind() = %v", err)
	}
	newAddr := server.ListenAddress()
	if newAddr != rebindAddr {
		t.Fatalf("Rebind listener = %q, want %q", newAddr, rebindAddr)
	}
	if conn, err := net.DialTimeout("tcp", oldAddr, 300*time.Millisecond); err == nil {
		conn.Close()
		t.Fatalf("old listener %q still accepting after Rebind", oldAddr)
	}
	conn, err := net.DialTimeout("tcp", newAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("new listener %q not accepting: %v", newAddr, err)
	}
	conn.Close()

	if err := server.Stop(); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	status = server.Status("127.0.0.1:7891")
	if status.Listening || status.Error != "" {
		t.Fatalf("Status(stopped) = %+v", status)
	}
	if _, err := net.DialTimeout("tcp", newAddr, 300*time.Millisecond); err == nil {
		t.Fatal("stopped proxy still accepts connections")
	}

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	failed := New(dialer, false, log.New(io.Discard, "", 0))
	if err := failed.Start(occupied.Addr().String()); err == nil {
		t.Fatal("Start(occupied port) = nil, want error")
	}
	status = failed.Status("127.0.0.1:7891")
	if status.Listening || status.Error == "" {
		t.Fatalf("Status(bind failure) = %+v", status)
	}
	if err := failed.Rebind("127.0.0.1:0"); err != nil {
		t.Fatalf("Rebind(after bind failure) = %v", err)
	}
	if !failed.Status("127.0.0.1:7891").Listening {
		t.Fatal("proxy did not recover on Rebind")
	}
	_ = failed.Stop()
}

func freeTCPAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestUpstreamErrorsAreLoggedWithoutCredentials(t *testing.T) {
	var logs bytes.Buffer
	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.70:8080"), ViaTailscale: true}, nil
		},
		dialFn: func(context.Context, string, netip.AddrPort) (net.Conn, error) {
			return nil, errors.New("dial failed")
		},
	}
	server := newTestProxy(t, dialer, false, log.New(&logs, "", 0))
	client := clientForProxy(t, server)
	req, err := http.NewRequest(http.MethodGet, "http://user:supersecret@example.test:8080/path", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("upstream failure request = %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("upstream failure status = %d, want 502", resp.StatusCode)
	}
	logText := logs.String()
	if !strings.Contains(logText, "example.test:8080") {
		t.Fatalf("log missing target host:port: %q", logText)
	}
	if strings.Contains(logText, "supersecret") || strings.Contains(logText, "user:") {
		t.Fatalf("log leaked credentials: %q", logText)
	}
}
