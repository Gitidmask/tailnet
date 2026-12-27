package proxy

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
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
	"sync/atomic"
	"testing"
	"time"
)

func newSOCKSConnection(t *testing.T, address string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, 3*time.Second)
	if err != nil {
		t.Fatalf("dial proxy %s: %v", address, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return conn
}

func socksGreeting(t *testing.T, conn net.Conn, methods ...byte) (byte, byte) {
	t.Helper()
	packet := append([]byte{5, byte(len(methods))}, methods...)
	if _, err := conn.Write(packet); err != nil {
		t.Fatalf("write SOCKS greeting: %v", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("read SOCKS greeting reply: %v", err)
	}
	return reply[0], reply[1]
}

func socksConnect(t *testing.T, conn net.Conn, host string, port uint16) byte {
	t.Helper()
	var packet []byte
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.Is4() {
			packet = append(packet, 1)
			raw := addr.As4()
			packet = append(packet, raw[:]...)
		} else {
			packet = append(packet, 4)
			raw := addr.As16()
			packet = append(packet, raw[:]...)
		}
	} else {
		if len(host) > 255 {
			t.Fatalf("host too long: %d", len(host))
		}
		packet = append(packet, 3, byte(len(host)))
		packet = append(packet, host...)
	}
	packet = binary.BigEndian.AppendUint16(packet, port)
	header := []byte{5, 1, 0}
	if _, err := conn.Write(append(header, packet...)); err != nil {
		t.Fatalf("write SOCKS CONNECT: %v", err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("read SOCKS CONNECT reply: %v", err)
	}
	if reply[0] != 5 {
		t.Fatalf("SOCKS reply version = %d, want 5", reply[0])
	}
	var addrBytes int
	switch reply[3] {
	case 1:
		addrBytes = 4
	case 3:
		var length [1]byte
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			t.Fatalf("read SOCKS reply domain length: %v", err)
		}
		addrBytes = int(length[0])
	case 4:
		addrBytes = 16
	default:
		t.Fatalf("SOCKS reply atyp = %d", reply[3])
	}
	discard := make([]byte, addrBytes+2)
	if _, err := io.ReadFull(conn, discard); err != nil {
		t.Fatalf("read SOCKS reply address: %v", err)
	}
	return reply[1]
}

func TestP1SOCKS5SharesListenerWithHTTPAndUsesPolicy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "shared-ok")
	}))
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.20:80"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstreamURL.Host)
		},
	}
	server := newTestProxy(t, dialer, false, nil)

	httpClient := clientForProxy(t, server)
	resp, err := httpClient.Get("http://http.tailnet.test/")
	if err != nil {
		t.Fatalf("HTTP through shared listener = %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "shared-ok" {
		t.Fatalf("HTTP through shared listener = %d %q", resp.StatusCode, body)
	}

	conn := newSOCKSConnection(t, server.ListenAddress())
	if version, method := socksGreeting(t, conn, 0); version != 5 || method != 0 {
		t.Fatalf("SOCKS greeting reply = %d/%d, want 5/0", version, method)
	}
	if code := socksConnect(t, conn, "socks.tailnet.test", 80); code != 0 {
		t.Fatalf("SOCKS CONNECT reply = %d, want 0", code)
	}
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: socks.tailnet.test\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatalf("write request through SOCKS: %v", err)
	}
	socksResp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read HTTP response through SOCKS: %v", err)
	}
	socksBody, _ := io.ReadAll(socksResp.Body)
	socksResp.Body.Close()
	if socksResp.StatusCode != http.StatusOK || string(socksBody) != "shared-ok" {
		t.Fatalf("HTTP through SOCKS = %d %q", socksResp.StatusCode, socksBody)
	}

	plans, _ := dialer.records()
	foundPlan := false
	for _, plan := range plans {
		if plan == "tcp socks.tailnet.test:80" {
			foundPlan = true
			break
		}
	}
	if !foundPlan {
		t.Fatalf("SOCKS target did not use shared policy Plan; calls=%v", plans)
	}

	plansBefore, dialsBefore := dialer.records()
	blocked := newSOCKSConnection(t, server.ListenAddress())
	if version, method := socksGreeting(t, blocked, 0); version != 5 || method != 0 {
		t.Fatalf("SOCKS greeting reply for blocked target = %d/%d", version, method)
	}
	if code := socksConnect(t, blocked, "127.0.0.1", 80); code == 0 {
		t.Fatal("SOCKS CONNECT to loopback = success, want denied")
	}
	time.Sleep(50 * time.Millisecond)
	plansAfter, dialsAfter := dialer.records()
	if len(plansAfter) != len(plansBefore) || len(dialsAfter) != len(dialsBefore) {
		t.Fatalf("blocked SOCKS target called policy/dial: plans %v -> %v, dials %v -> %v",
			plansBefore, plansAfter, dialsBefore, dialsAfter)
	}
}

func TestP1PlanFailureStatusDependsOnAllowPublic(t *testing.T) {
	tests := []struct {
		name        string
		allowPublic bool
		wantStatus  int
		wantBody    string
	}{
		{name: "tailnet only", allowPublic: false, wantStatus: http.StatusForbidden, wantBody: "target not in tailnet"},
		{name: "public allowed", allowPublic: true, wantStatus: http.StatusBadGateway, wantBody: "upstream request failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dialer := &fakeDialer{
				planFn: func(context.Context, string, string) (Plan, error) {
					return Plan{}, errors.New("DNS lookup failed")
				},
			}
			server := newTestProxy(t, dialer, test.allowPublic, log.New(io.Discard, "", 0))
			client := clientForProxy(t, server)
			resp, err := client.Get("http://unresolvable.example/")
			if err != nil {
				t.Fatalf("proxy request = %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != test.wantStatus || !strings.Contains(string(body), test.wantBody) {
				t.Fatalf("response = %d %q, want %d containing %q", resp.StatusCode, body, test.wantStatus, test.wantBody)
			}
			_, dials := dialer.records()
			if len(dials) != 0 {
				t.Fatalf("plan failure dialed upstream: %v", dials)
			}
		})
	}
}

type proxyCountingListener struct {
	net.Listener
	accepts atomic.Int32
}

func (l *proxyCountingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err == nil {
		l.accepts.Add(1)
	}
	return conn, err
}

func TestP1PlainHTTPReusesSharedTransport(t *testing.T) {
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "reuse-ok")
	}))
	counted := &proxyCountingListener{Listener: upstream.Listener}
	upstream.Listener = counted
	upstream.Start()
	defer upstream.Close()

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.30:80"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	proxyURL, err := url.Parse("http://" + server.ListenAddress())
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: false,
		ForceAttemptHTTP2: false,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	for i := 0; i < 2; i++ {
		resp, err := client.Get(fmt.Sprintf("http://reuse.example/request-%d", i))
		if err != nil {
			t.Fatalf("request %d = %v", i, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != "reuse-ok" {
			t.Fatalf("request %d = %d %q", i, resp.StatusCode, body)
		}
	}
	if got := counted.accepts.Load(); got != 1 {
		t.Fatalf("upstream TCP accepts = %d, want 1 (shared http.Transport should reuse connection)", got)
	}
}

func TestP1ProxyStatusReportsBothProtocols(t *testing.T) {
	server := newTestProxy(t, &fakeDialer{}, false, log.New(io.Discard, "", 0))
	raw, err := json.Marshal(server.Status("127.0.0.1:7891"))
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	protocols, ok := obj["protocols"].([]any)
	if !ok || len(protocols) != 2 || protocols[0] != "http" || protocols[1] != "socks5" {
		t.Fatalf("proxy status protocols = %#v, want [http socks5]", obj["protocols"])
	}
}

func TestP1ConnectPropagatesUpstreamHalfClose(t *testing.T) {
	upstreamListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstreamListener.Close()
	upstreamErr := make(chan error, 1)
	go func() {
		conn, err := upstreamListener.Accept()
		if err != nil {
			upstreamErr <- err
			return
		}
		defer conn.Close()
		hello := make([]byte, len("hello"))
		if _, err := io.ReadFull(conn, hello); err != nil {
			upstreamErr <- err
			return
		}
		if string(hello) != "hello" {
			upstreamErr <- fmt.Errorf("upstream read %q", hello)
			return
		}
		if _, err := io.WriteString(conn, "world"); err != nil {
			upstreamErr <- err
			return
		}
		if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
			upstreamErr <- err
			return
		}
		more, err := io.ReadAll(conn)
		if err != nil {
			upstreamErr <- err
			return
		}
		if string(more) != "more" {
			upstreamErr <- fmt.Errorf("upstream read after half-close = %q", more)
			return
		}
		upstreamErr <- nil
	}()

	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.40:443"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstreamListener.Addr().String())
		},
	}
	server := newTestProxy(t, dialer, false, nil)
	conn, err := net.DialTimeout("tcp", server.ListenAddress(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, "CONNECT example.test:443 HTTP/1.1\r\nHost: example.test:443\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	if _, err := io.WriteString(conn, "hello"); err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read after upstream half-close = %v", err)
	}
	if string(response) != "world" {
		t.Fatalf("half-close response = %q, want world", response)
	}
	if _, err := io.WriteString(conn, "more"); err != nil {
		t.Fatalf("write after upstream half-close = %v", err)
	}
	_ = conn.Close()
	select {
	case err := <-upstreamErr:
		if err != nil {
			t.Fatalf("upstream = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not finish after half-close test")
	}
}

func TestP1SOCKSStopAndRebindCloseActiveConnections(t *testing.T) {
	echoListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoListener.Close()
	go func() {
		for {
			conn, err := echoListener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.50:80"), ViaTailscale: true}, nil
		},
		dialFn: func(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, echoListener.Addr().String())
		},
	}
	server := newTestProxy(t, dialer, false, log.New(io.Discard, "", 0))
	oldConn := newSOCKSConnection(t, server.ListenAddress())
	if version, method := socksGreeting(t, oldConn, 0); version != 5 || method != 0 {
		t.Fatalf("SOCKS greeting = %d/%d", version, method)
	}
	if code := socksConnect(t, oldConn, "tailnet.example", 80); code != 0 {
		t.Fatalf("SOCKS CONNECT = %d, want 0", code)
	}
	if _, err := io.WriteString(oldConn, "ping"); err != nil {
		t.Fatal(err)
	}
	echoed := make([]byte, 4)
	if _, err := io.ReadFull(oldConn, echoed); err != nil || string(echoed) != "ping" {
		t.Fatalf("SOCKS echo = %q, %v", echoed, err)
	}

	newAddr := freeTCPAddr(t)
	if err := server.Rebind(newAddr); err != nil {
		t.Fatalf("Rebind() = %v", err)
	}
	_ = oldConn.SetReadDeadline(time.Now().Add(time.Second))
	var probe [1]byte
	if _, err := oldConn.Read(probe[:]); err == nil {
		t.Fatal("active SOCKS connection remained open after Rebind")
	}

	reboundConn := newSOCKSConnection(t, newAddr)
	if version, method := socksGreeting(t, reboundConn, 0); version != 5 || method != 0 {
		t.Fatalf("rebound SOCKS greeting = %d/%d", version, method)
	}
	if code := socksConnect(t, reboundConn, "tailnet.example", 80); code != 0 {
		t.Fatalf("rebound SOCKS CONNECT = %d, want 0", code)
	}
	if err := server.Stop(); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	_ = reboundConn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := reboundConn.Read(probe[:]); err == nil {
		t.Fatal("active SOCKS connection remained open after Stop")
	}
}

type closeCountingConn struct {
	net.Conn
	closes atomic.Int32
}

func (c *closeCountingConn) Close() error {
	c.closes.Add(1)
	return nil
}

func TestP1ForwardExplicitlyClosesRejectedUpstream(t *testing.T) {
	clientConn := &closeCountingConn{}
	upstreamConn := &closeCountingConn{}
	dialer := &fakeDialer{
		planFn: func(context.Context, string, string) (Plan, error) {
			return Plan{AddrPort: netip.MustParseAddrPort("203.0.113.60:80"), ViaTailscale: true}, nil
		},
		dialFn: func(context.Context, string, netip.AddrPort) (net.Conn, error) {
			return upstreamConn, nil
		},
	}
	server := New(dialer, false, log.New(io.Discard, "", 0))
	tracker := newConnTracker()
	tracker.CloseAll()
	runtime := &forwardRuntime{listen: "127.0.0.1:0", target: "forward.tailnet:80"}

	server.handleForwardConn(runtime, clientConn, tracker)

	if got := clientConn.closes.Load(); got != 1 {
		t.Fatalf("client Close calls = %d, want 1", got)
	}
	if got := upstreamConn.closes.Load(); got < 2 {
		t.Fatalf("rejected upstream Close calls = %d, want 2 (tracker rejection and explicit handleForwardConn close)", got)
	}
}
