package proxy

import (
	"bufio"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

type benchmarkDialer struct {
	plan netip.AddrPort
	dial netip.AddrPort
}

func (d benchmarkDialer) Plan(context.Context, string, string) (Plan, error) {
	return Plan{AddrPort: d.plan, ViaTailscale: true}, nil
}

func (d benchmarkDialer) DialResolved(ctx context.Context, network string, _ netip.AddrPort) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, network, d.dial.String())
}

func startBenchmarkProxy(b *testing.B, plan, dial netip.AddrPort) *Server {
	b.Helper()
	server := New(benchmarkDialer{plan: plan, dial: dial}, false, log.New(io.Discard, "", 0))
	if err := server.Start("127.0.0.1:0"); err != nil {
		b.Fatalf("proxy.Start() = %v", err)
	}
	b.Cleanup(func() { _ = server.Stop() })
	return server
}

func startEchoServer(b *testing.B) (net.Listener, netip.AddrPort) {
	b.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		b.Fatalf("Listen() = %v", err)
	}
	b.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	tcpAddr := listener.Addr().(*net.TCPAddr)
	addr, ok := netip.AddrFromSlice(tcpAddr.IP)
	if !ok {
		b.Fatalf("invalid listener IP %s", tcpAddr.IP)
	}
	return listener, netip.AddrPortFrom(addr.Unmap(), uint16(tcpAddr.Port))
}

func BenchmarkProxyHTTPForward(b *testing.B) {
	const payloadSize = 1024
	payload := make([]byte, payloadSize)
	for i := range payload {
		payload[i] = byte(i)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer upstream.Close()
	listenerAddr := upstream.Listener.Addr().(*net.TCPAddr)
	listenerIP, ok := netip.AddrFromSlice(listenerAddr.IP)
	if !ok {
		b.Fatalf("invalid upstream IP %s", listenerAddr.IP)
	}
	server := startBenchmarkProxy(
		b,
		netip.MustParseAddrPort("203.0.113.10:80"),
		netip.AddrPortFrom(listenerIP.Unmap(), uint16(listenerAddr.Port)),
	)
	proxyURL, err := url.Parse("http://" + server.ListenAddress())
	if err != nil {
		b.Fatal(err)
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyURL(proxyURL),
		MaxIdleConnsPerHost:   32,
		MaxConnsPerHost:       32,
		ForceAttemptHTTP2:     false,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: 0,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	targetURL := "http://example.test/benchmark"
	warm, err := client.Get(targetURL)
	if err != nil {
		b.Fatalf("warmup GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, warm.Body)
	_ = warm.Body.Close()

	b.ReportAllocs()
	b.SetBytes(payloadSize)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response, err := client.Get(targetURL)
		if err != nil {
			b.Fatalf("GET: %v", err)
		}
		written, err := io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if err != nil {
			b.Fatalf("read response: %v", err)
		}
		if written != payloadSize {
			b.Fatalf("read %d bytes, want %d", written, payloadSize)
		}
	}
}

func BenchmarkProxyConnectEcho(b *testing.B) {
	const payloadSize = 1024
	payload := make([]byte, payloadSize)
	_, target := startEchoServer(b)
	server := startBenchmarkProxy(b, netip.MustParseAddrPort("203.0.113.10:443"), target)
	proxyAddr := server.ListenAddress()
	b.ReportAllocs()
	b.SetBytes(payloadSize)
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		conn, err := net.Dial("tcp4", proxyAddr)
		if err != nil {
			b.Fatalf("dial proxy: %v", err)
		}
		if _, err := conn.Write([]byte("CONNECT example.test:443 HTTP/1.1\r\nHost: example.test:443\r\n\r\n")); err != nil {
			_ = conn.Close()
			b.Fatalf("write CONNECT: %v", err)
		}
		reader := bufio.NewReader(conn)
		status, err := reader.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			b.Fatalf("read CONNECT status: %v", err)
		}
		if !strings.Contains(status, " 200 ") {
			_ = conn.Close()
			b.Fatalf("CONNECT status = %q", strings.TrimSpace(status))
		}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				_ = conn.Close()
				b.Fatalf("read CONNECT header: %v", err)
			}
			if line == "\r\n" {
				break
			}
		}
		if _, err := conn.Write(payload); err != nil {
			_ = conn.Close()
			b.Fatalf("write tunnel payload: %v", err)
		}
		echoed := make([]byte, payloadSize)
		if _, err := io.ReadFull(reader, echoed); err != nil {
			_ = conn.Close()
			b.Fatalf("read tunnel payload: %v", err)
		}
		_ = conn.Close()
	}
}
