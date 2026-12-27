package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
)

type serverLockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *serverLockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *serverLockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type rawServerFixture struct {
	app        *App
	dataDir    string
	configPath string
	local      *serverFakeLocal
	tracker    *backendTracker
	logs       *serverLockedBuffer
}

func newRawServerFixture(t *testing.T, dataDir, rawConfig, upstreamAddr string, validate func(string) (bind.InterfaceInfo, error)) *rawServerFixture {
	t.Helper()
	if dataDir == "" {
		dataDir = t.TempDir()
	}
	configPath := config.ConfigPath(dataDir)
	if err := os.WriteFile(configPath, []byte(rawConfig), 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}
	if validate == nil {
		validate = validServerInterface
	}
	local := newServerFakeLocal()
	tracker := &backendTracker{
		local:    local,
		dialAddr: upstreamAddr,
	}
	logs := &serverLockedBuffer{}
	app, err := New(Options{
		DataDir:           dataDir,
		ConfigPath:        configPath,
		ControlListen:     "127.0.0.1:0",
		ControlToken:      serverTestToken,
		Logger:            log.New(logs, "", 0),
		PollInterval:      20 * time.Millisecond,
		StatusTimeout:     time.Second,
		ValidateInterface: validate,
		NewBackend:        tracker.factory,
	})
	if err != nil {
		t.Fatalf("server.New() = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})
	return &rawServerFixture{
		app:        app,
		dataDir:    dataDir,
		configPath: configPath,
		local:      local,
		tracker:    tracker,
		logs:       logs,
	}
}

func (f *rawServerFixture) start(t *testing.T) {
	t.Helper()
	if err := f.app.StartControl(); err != nil {
		t.Fatalf("StartControl() = %v", err)
	}
	if err := f.app.StartRuntime(context.Background()); err != nil {
		t.Fatalf("StartRuntime() = %v", err)
	}
}

func statusMap(t *testing.T, app *App) map[string]any {
	t.Helper()
	code, data := controlCall(t, app, http.MethodGet, "/api/status", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/status = %d: %s", code, data)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode status map: %v: %s", err, data)
	}
	return decoded
}

func forwardItems(t *testing.T, status map[string]any) []map[string]any {
	t.Helper()
	raw, ok := status["forwards"].([]any)
	if !ok {
		t.Fatalf("status.forwards = %#v, want array", status["forwards"])
	}
	items := make([]map[string]any, 0, len(raw))
	for i, entry := range raw {
		item, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("status.forwards[%d] = %#v, want object", i, entry)
		}
		items = append(items, item)
	}
	return items
}

func waitUntil(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", timeout)
}

func startEchoTCPServer(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var accepts atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepts.Add(1)
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	return listener.Addr().String(), &accepts
}

func tryForwardEcho(address, payload string) error {
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, payload); err != nil {
		return err
	}
	buf := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, buf); err != nil {
		return err
	}
	if string(buf) != payload {
		return fmt.Errorf("echo = %q, want %q", buf, payload)
	}
	return nil
}

func rawProxyRequest(t *testing.T, proxyAddr, request string) (*http.Response, string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", proxyAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial proxy %s: %v", proxyAddr, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatalf("write proxy request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read proxy response: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(body)
}

func basicHeader(username, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func serverSocksGreeting(t *testing.T, conn net.Conn, methods ...byte) (byte, byte) {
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

func serverSocksAuth(t *testing.T, conn net.Conn, username, password string) (byte, byte) {
	t.Helper()
	if len(username) > 255 || len(password) > 255 {
		t.Fatal("SOCKS credentials exceed 255 bytes")
	}
	packet := []byte{1, byte(len(username))}
	packet = append(packet, username...)
	packet = append(packet, byte(len(password)))
	packet = append(packet, password...)
	if _, err := conn.Write(packet); err != nil {
		t.Fatalf("write SOCKS auth: %v", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("read SOCKS auth reply: %v", err)
	}
	return reply[0], reply[1]
}

func serverSocksConnect(t *testing.T, conn net.Conn, host string, port uint16) byte {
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
		packet = append(packet, 3, byte(len(host)))
		packet = append(packet, host...)
	}
	packet = binary.BigEndian.AppendUint16(packet, port)
	if _, err := conn.Write(append([]byte{5, 1, 0}, packet...)); err != nil {
		t.Fatalf("write SOCKS CONNECT: %v", err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("read SOCKS CONNECT reply: %v", err)
	}
	if reply[0] != 5 {
		t.Fatalf("SOCKS reply version = %d, want 5", reply[0])
	}
	var addressBytes int
	switch reply[3] {
	case 1:
		addressBytes = 4
	case 3:
		var length [1]byte
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			t.Fatalf("read SOCKS reply domain length: %v", err)
		}
		addressBytes = int(length[0])
	case 4:
		addressBytes = 16
	default:
		t.Fatalf("SOCKS reply atyp = %d", reply[3])
	}
	discard := make([]byte, addressBytes+2)
	if _, err := io.ReadFull(conn, discard); err != nil {
		t.Fatalf("read SOCKS reply address: %v", err)
	}
	return reply[1]
}

func rawServerSOCKSConn(t *testing.T, address string) net.Conn {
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

func TestP1ForwardsLifecycleAndPolicy(t *testing.T) {
	echoAddr, echoAccepts := startEchoTCPServer(t)
	proxyAddr := freeServerAddr(t)
	oldForward := freeServerAddr(t)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"forwards":[{"listen":%q,"target":"db.tailnet:5432"}]
	}`, proxyAddr, oldForward)
	fixture := newRawServerFixture(t, "", rawConfig, echoAddr, nil)
	fixture.start(t)

	status := statusMap(t, fixture.app)
	items := forwardItems(t, status)
	if len(items) != 1 || items[0]["listen"] != oldForward ||
		items[0]["target"] != "db.tailnet:5432" || items[0]["listening"] != true ||
		items[0]["error"] != "" {
		t.Fatalf("initial status.forwards = %#v", items)
	}
	proxyObj, _ := status["proxy"].(map[string]any)
	protocols, ok := proxyObj["protocols"].([]any)
	if !ok || len(protocols) != 2 || protocols[0] != "http" || protocols[1] != "socks5" {
		t.Fatalf("status.proxy.protocols = %#v", proxyObj["protocols"])
	}
	code, healthRaw := controlCall(t, fixture.app, http.MethodGet, "/api/health", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/health = %d: %s", code, healthRaw)
	}
	var health map[string]any
	if err := json.Unmarshal(healthRaw, &health); err != nil {
		t.Fatal(err)
	}
	if health["forwardsListening"] != float64(1) || health["forwardsTotal"] != float64(1) {
		t.Fatalf("health forwards = %#v", health)
	}
	if err := tryForwardEcho(oldForward, "before-update"); err != nil {
		t.Fatalf("initial forward = %v", err)
	}

	newAllowed := freeServerAddr(t)
	newBlocked := freeServerAddr(t)
	patch := fmt.Sprintf(`{"forwards":[
		{"listen":%q,"target":"db.tailnet:5432"},
		{"listen":%q,"target":"127.0.0.1:80"}
	]}`, newAllowed, newBlocked)
	code, raw := controlCall(t, fixture.app, http.MethodPut, "/api/settings", patch)
	if code != http.StatusOK {
		t.Fatalf("PUT forwards = %d: %s", code, raw)
	}
	if got := len(fixture.tracker.snapshot()); got != 1 {
		t.Fatalf("forward update restarted tsnet: %d backends", got)
	}
	if conn, err := net.DialTimeout("tcp", oldForward, 200*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("old forward listener still accepting after update")
	}
	if err := tryForwardEcho(newAllowed, "after-update"); err != nil {
		t.Fatalf("updated forward = %v", err)
	}

	beforeBlocked := echoAccepts.Load()
	blockedConn, err := net.DialTimeout("tcp", newBlocked, 2*time.Second)
	if err != nil {
		t.Fatalf("dial blocked forward = %v", err)
	}
	_ = blockedConn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	_, _ = blockedConn.Write([]byte("must-not-reach"))
	var leak [8]byte
	n, readErr := blockedConn.Read(leak[:])
	_ = blockedConn.Close()
	if n != 0 {
		t.Fatalf("blocked forward returned %q (readErr=%v), want closed", leak[:n], readErr)
	}
	time.Sleep(100 * time.Millisecond)
	if echoAccepts.Load() != beforeBlocked {
		t.Fatalf("blocked forward dialed upstream: accepts %d -> %d", beforeBlocked, echoAccepts.Load())
	}

	items = forwardItems(t, statusMap(t, fixture.app))
	if len(items) != 2 || items[0]["listen"] != newAllowed || items[0]["listening"] != true ||
		items[1]["listen"] != newBlocked || items[1]["listening"] != true {
		t.Fatalf("updated status.forwards = %#v", items)
	}

	for _, invalid := range []string{
		fmt.Sprintf(`{"forwards":[{"listen":%q,"target":"a.tailnet:1"},{"listen":%q,"target":"b.tailnet:2"}]}`, newAllowed, newAllowed),
		fmt.Sprintf(`{"forwards":[{"listen":%q,"target":"a.tailnet:1"}]}`, proxyAddr),
	} {
		code, raw = controlCall(t, fixture.app, http.MethodPut, "/api/settings", invalid)
		if code != http.StatusBadRequest {
			t.Fatalf("invalid forwards PUT = %d, want 400: %s", code, raw)
		}
	}

	if err := fixture.app.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if conn, err := net.DialTimeout("tcp", newAllowed, 200*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("forward still listening after shutdown")
	}
}

func TestP1ForwardsFailClosedAndRecover(t *testing.T) {
	echoAddr, _ := startEchoTCPServer(t)
	forwardAddr := freeServerAddr(t)
	proxyAddr := freeServerAddr(t)
	var available atomic.Bool
	available.Store(true)
	validate := func(name string) (bind.InterfaceInfo, error) {
		if !available.Load() {
			return bind.InterfaceInfo{}, errors.New("interface down")
		}
		return validServerInterface(name)
	}
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"forwards":[{"listen":%q,"target":"db.tailnet:5432"}]
	}`, proxyAddr, forwardAddr)
	fixture := newRawServerFixture(t, "", rawConfig, echoAddr, validate)
	fixture.start(t)
	if err := tryForwardEcho(forwardAddr, "before-loss"); err != nil {
		t.Fatalf("initial forward = %v", err)
	}

	available.Store(false)
	waitUntil(t, 3*time.Second, func() bool {
		status, err := fixture.app.Status(context.Background())
		if err != nil || status.State != "failed" {
			return false
		}
		return tryForwardEcho(forwardAddr, "after-loss") != nil
	})

	available.Store(true)
	waitUntil(t, 3*time.Second, func() bool {
		status, err := fixture.app.Status(context.Background())
		if err != nil || status.State != "running" {
			return false
		}
		return tryForwardEcho(forwardAddr, "after-recover") == nil
	})
	items := forwardItems(t, statusMap(t, fixture.app))
	if len(items) != 1 || items[0]["listening"] != true || items[0]["error"] != "" {
		t.Fatalf("recovered status.forwards = %#v", items)
	}
}

func TestP1ProxyAuthHTTPAndSOCKS(t *testing.T) {
	var leakedProxyAuth atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if value := r.Header.Get("Proxy-Authorization"); value != "" {
			leakedProxyAuth.Store(value)
		}
		_, _ = io.WriteString(w, "auth-ok")
	}))
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxyAddr := freeServerAddr(t)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"proxyAuth":{"username":"alice","password":"s3cret-pass"}
	}`, proxyAddr)
	fixture := newRawServerFixture(t, "", rawConfig, upstreamURL.Host, nil)
	fixture.start(t)

	resp, body := rawProxyRequest(t, proxyAddr,
		"GET http://example.test/ HTTP/1.1\r\nHost: example.test\r\nConnection: close\r\n\r\n")
	if resp.StatusCode != http.StatusProxyAuthRequired ||
		resp.Header.Get("Proxy-Authenticate") != `Basic realm="tailnet"` {
		t.Fatalf("missing auth response = %d, header=%q, body=%q", resp.StatusCode, resp.Header.Get("Proxy-Authenticate"), body)
	}

	resp, body = rawProxyRequest(t, proxyAddr,
		"GET http://example.test/ HTTP/1.1\r\nHost: example.test\r\nProxy-Authorization: "+
			basicHeader("alice", "wrong")+"\r\nConnection: close\r\n\r\n")
	if resp.StatusCode != http.StatusProxyAuthRequired ||
		resp.Header.Get("Proxy-Authenticate") != `Basic realm="tailnet"` {
		t.Fatalf("wrong auth response = %d, header=%q, body=%q", resp.StatusCode, resp.Header.Get("Proxy-Authenticate"), body)
	}

	resp, body = rawProxyRequest(t, proxyAddr,
		"GET http://example.test/ HTTP/1.1\r\nHost: example.test\r\nProxy-Authorization: "+
			basicHeader("alice", "s3cret-pass")+"\r\nConnection: close\r\n\r\n")
	if resp.StatusCode != http.StatusOK || body != "auth-ok" {
		t.Fatalf("correct auth response = %d %q", resp.StatusCode, body)
	}
	if value := leakedProxyAuth.Load(); value != nil {
		t.Fatalf("upstream saw Proxy-Authorization = %q", value)
	}

	noAuth := rawServerSOCKSConn(t, proxyAddr)
	if version, method := serverSocksGreeting(t, noAuth, 0); version != 5 || method != 255 {
		t.Fatalf("SOCKS no-auth offer reply = %d/%d, want 5/255", version, method)
	}
	_ = noAuth.Close()

	wrongAuth := rawServerSOCKSConn(t, proxyAddr)
	if version, method := serverSocksGreeting(t, wrongAuth, 2); version != 5 || method != 2 {
		t.Fatalf("SOCKS password offer reply = %d/%d, want 5/2", version, method)
	}
	if version, status := serverSocksAuth(t, wrongAuth, "alice", "wrong"); version != 1 || status != 1 {
		t.Fatalf("SOCKS wrong auth reply = %d/%d, want 1/1", version, status)
	}
	_ = wrongAuth.Close()

	goodAuth := rawServerSOCKSConn(t, proxyAddr)
	if version, method := serverSocksGreeting(t, goodAuth, 2); version != 5 || method != 2 {
		t.Fatalf("SOCKS password offer reply = %d/%d, want 5/2", version, method)
	}
	if version, status := serverSocksAuth(t, goodAuth, "alice", "s3cret-pass"); version != 1 || status != 0 {
		t.Fatalf("SOCKS auth reply = %d/%d, want 1/0", version, status)
	}
	if code := serverSocksConnect(t, goodAuth, "db.tailnet", 80); code != 0 {
		t.Fatalf("SOCKS CONNECT reply = %d, want 0", code)
	}
	if _, err := io.WriteString(goodAuth, "GET / HTTP/1.1\r\nHost: db.tailnet\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatalf("write request through SOCKS: %v", err)
	}
	socksResp, err := http.ReadResponse(bufio.NewReader(goodAuth), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read HTTP response through SOCKS: %v", err)
	}
	socksBody, _ := io.ReadAll(socksResp.Body)
	socksResp.Body.Close()
	if socksResp.StatusCode != http.StatusOK || string(socksBody) != "auth-ok" {
		t.Fatalf("SOCKS authenticated response = %d %q", socksResp.StatusCode, socksBody)
	}
	_ = goodAuth.Close()

	logs := fixture.logs.String()
	if strings.Contains(logs, "s3cret-pass") {
		t.Fatalf("logs leaked proxy password: %q", logs)
	}
}

func TestP1ProxyAuthPasswordFileReloadAndFailClosed(t *testing.T) {
	var leakedProxyAuth atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if value := r.Header.Get("Proxy-Authorization"); value != "" {
			leakedProxyAuth.Store(value)
		}
		_, _ = io.WriteString(w, "file-auth-ok")
	}))
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	authPath := filepath.Join(dataDir, "auth.txt")
	if err := os.WriteFile(authPath, []byte("file-secret\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	proxyAddr := freeServerAddr(t)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"proxyAuth":{"username":"alice","passwordFile":"auth.txt"}
	}`, proxyAddr)
	fixture := newRawServerFixture(t, dataDir, rawConfig, upstreamURL.Host, nil)
	fixture.start(t)

	requestWithPassword := func(password string) (int, string) {
		resp, body := rawProxyRequest(t, proxyAddr,
			"GET http://example.test/ HTTP/1.1\r\nHost: example.test\r\nProxy-Authorization: "+
				basicHeader("alice", password)+"\r\nConnection: close\r\n\r\n")
		return resp.StatusCode, body
	}
	if code, _ := requestWithPassword(""); code != http.StatusProxyAuthRequired {
		t.Fatalf("missing auth status = %d, want 407", code)
	}
	if code, body := requestWithPassword("file-secret"); code != http.StatusOK || body != "file-auth-ok" {
		t.Fatalf("file password auth = %d %q", code, body)
	}
	if code, _ := requestWithPassword("file-secret\r\n"); code != http.StatusProxyAuthRequired {
		t.Fatalf("password with trailing CRLF was accepted: %d", code)
	}

	if err := os.WriteFile(authPath, []byte("rotated-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, raw := controlCall(t, fixture.app, http.MethodPut, "/api/settings",
		`{"proxyAuth":{"username":"alice","passwordFile":"auth.txt"}}`)
	if code != http.StatusOK {
		t.Fatalf("reload password file PUT = %d: %s", code, raw)
	}
	if got := len(fixture.tracker.snapshot()); got != 1 {
		t.Fatalf("proxyAuth update restarted tsnet: %d backends", got)
	}
	if code, _ := requestWithPassword("file-secret"); code != http.StatusProxyAuthRequired {
		t.Fatalf("old file password still accepted: %d", code)
	}
	if code, body := requestWithPassword("rotated-secret"); code != http.StatusOK || body != "file-auth-ok" {
		t.Fatalf("rotated file password auth = %d %q", code, body)
	}

	if err := os.WriteFile(authPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, raw = controlCall(t, fixture.app, http.MethodPut, "/api/settings",
		`{"proxyAuth":{"username":"alice","passwordFile":"auth.txt"}}`)
	if code != http.StatusOK {
		t.Fatalf("empty password file PUT = %d: %s", code, raw)
	}
	status := statusMap(t, fixture.app)
	proxyObj, _ := status["proxy"].(map[string]any)
	if proxyObj["listening"] != false || proxyObj["error"] == "" {
		t.Fatalf("status.proxy after failed auth = %#v, want not listening with error", proxyObj)
	}
	if conn, err := net.DialTimeout("tcp", proxyAddr, 200*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("proxy still listening after password file failure")
	}

	if err := os.WriteFile(authPath, []byte("recovered-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, raw = controlCall(t, fixture.app, http.MethodPut, "/api/settings",
		`{"proxyAuth":{"username":"alice","passwordFile":"auth.txt"}}`)
	if code != http.StatusOK {
		t.Fatalf("recovered password file PUT = %d: %s", code, raw)
	}
	if code, body := requestWithPassword("recovered-pass"); code != http.StatusOK || body != "file-auth-ok" {
		t.Fatalf("recovered file password auth = %d %q", code, body)
	}
	if value := leakedProxyAuth.Load(); value != nil {
		t.Fatalf("upstream saw Proxy-Authorization = %q", value)
	}
	logs := fixture.logs.String()
	for _, secret := range []string{"file-secret", "rotated-secret", "recovered-pass"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("logs leaked password-file content %q: %q", secret, logs)
		}
	}
}

func TestP1ForwardBindFailureIsReportedAndRecovers(t *testing.T) {
	echoAddr, _ := startEchoTCPServer(t)
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	forwardAddr := occupied.Addr().String()
	proxyAddr := freeServerAddr(t)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"forwards":[{"listen":%q,"target":"db.tailnet:5432"}]
	}`, proxyAddr, forwardAddr)
	fixture := newRawServerFixture(t, "", rawConfig, echoAddr, nil)
	fixture.start(t)

	items := forwardItems(t, statusMap(t, fixture.app))
	if len(items) != 1 || items[0]["listening"] != false || items[0]["error"] == "" {
		t.Fatalf("status.forwards on bind failure = %#v, want listening=false with error", items)
	}
	status := statusMap(t, fixture.app)
	proxyObj, _ := status["proxy"].(map[string]any)
	if status["state"] != "running" || proxyObj["listening"] != true {
		t.Fatalf("status on forward bind failure = %#v, want main proxy running", status)
	}

	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	code, raw := controlCall(t, fixture.app, http.MethodPut, "/api/settings",
		fmt.Sprintf(`{"forwards":[{"listen":%q,"target":"db.tailnet:5432"}]}`, forwardAddr))
	if code != http.StatusOK {
		t.Fatalf("rebuild forward PUT = %d: %s", code, raw)
	}
	waitUntil(t, 3*time.Second, func() bool {
		items := forwardItems(t, statusMap(t, fixture.app))
		return len(items) == 1 && items[0]["listening"] == true && items[0]["error"] == ""
	})
	if err := tryForwardEcho(forwardAddr, "recovered"); err != nil {
		t.Fatalf("recovered forward = %v", err)
	}
}

func TestP1ForwardsIgnoreProxyAuth(t *testing.T) {
	echoAddr, _ := startEchoTCPServer(t)
	forwardAddr := freeServerAddr(t)
	proxyAddr := freeServerAddr(t)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"forwards":[{"listen":%q,"target":"db.tailnet:5432"}],
		"proxyAuth":{"username":"alice","password":"forward-secret"}
	}`, proxyAddr, forwardAddr)
	fixture := newRawServerFixture(t, "", rawConfig, echoAddr, nil)
	fixture.start(t)

	items := forwardItems(t, statusMap(t, fixture.app))
	if len(items) != 1 || items[0]["listening"] != true {
		t.Fatalf("forward status = %#v, want listening", items)
	}
	if err := tryForwardEcho(forwardAddr, "no-proxy-auth"); err != nil {
		t.Fatalf("forward with proxyAuth enabled = %v", err)
	}
	resp, _ := rawProxyRequest(t, proxyAddr,
		"GET http://example.test/ HTTP/1.1\r\nHost: example.test\r\nConnection: close\r\n\r\n")
	if resp.StatusCode != http.StatusProxyAuthRequired {
		t.Fatalf("main proxy without auth = %d, want 407", resp.StatusCode)
	}
}

func TestP1SwapListenAddrAndForwards(t *testing.T) {
	echoAddr, _ := startEchoTCPServer(t)
	firstListen := freeServerAddr(t)
	forwardListen := freeServerAddr(t)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":true,
		"forwards":[{"listen":%q,"target":"db.tailnet:5432"}]
	}`, firstListen, forwardListen)
	fixture := newRawServerFixture(t, "", rawConfig, echoAddr, nil)
	fixture.start(t)

	code, raw := controlCall(t, fixture.app, http.MethodPut, "/api/settings",
		fmt.Sprintf(`{"listenAddr":%q,"forwards":[{"listen":%q,"target":"db.tailnet:5432"}]}`,
			forwardListen, firstListen))
	if code != http.StatusOK {
		t.Fatalf("swap PUT = %d: %s", code, raw)
	}
	status := statusMap(t, fixture.app)
	proxyObj, _ := status["proxy"].(map[string]any)
	if proxyObj["listening"] != true || proxyObj["address"] != forwardListen {
		t.Fatalf("status.proxy after swap = %#v", proxyObj)
	}
	items := forwardItems(t, status)
	if len(items) != 1 || items[0]["listen"] != firstListen || items[0]["listening"] != true {
		t.Fatalf("status.forwards after swap = %#v", items)
	}
	if err := tryForwardEcho(firstListen, "swapped-forward"); err != nil {
		t.Fatalf("forward on old proxy address = %v", err)
	}
	mainConn := rawServerSOCKSConn(t, forwardListen)
	if version, method := serverSocksGreeting(t, mainConn, 0); version != 5 || method != 0 {
		t.Fatalf("new proxy address SOCKS greeting = %d/%d, want 5/0", version, method)
	}
	_ = mainConn.Close()
}

type fallbackBackend struct {
	local       *serverFakeLocal
	upstream    string
	planCallsMu sync.Mutex
	planCalls   []string
}

func (b *fallbackBackend) Start() error { return nil }
func (b *fallbackBackend) Close() error { return nil }
func (b *fallbackBackend) LocalClient() (runtime.LocalClient, error) {
	return b.local, nil
}
func (b *fallbackBackend) Plan(_ context.Context, _, addr string) (netip.AddrPort, bool, error) {
	b.planCallsMu.Lock()
	b.planCalls = append(b.planCalls, addr)
	b.planCallsMu.Unlock()
	switch addr {
	case "short:80":
		return netip.AddrPort{}, false, errors.New("short name lookup failed")
	case "short.tail.example.ts.net:80":
		return netip.MustParseAddrPort("203.0.113.10:80"), true, nil
	default:
		return netip.AddrPort{}, false, fmt.Errorf("unexpected plan address %q", addr)
	}
}
func (b *fallbackBackend) Dial(ctx context.Context, network, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, b.upstream)
}

func TestP1ShortNameFallbackWorksThroughSOCKS(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "fallback-ok")
	}))
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	local := newServerFakeLocal()
	backend := &fallbackBackend{local: local, upstream: upstreamURL.Host}
	dataDir := t.TempDir()
	proxyAddr := freeServerAddr(t)
	configPath := config.ConfigPath(dataDir)
	rawConfig := fmt.Sprintf(`{
		"interfaceName":"Ethernet",
		"listenAddr":%q,
		"allowPublic":false
	}`, proxyAddr)
	if err := os.WriteFile(configPath, []byte(rawConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := New(Options{
		DataDir:           dataDir,
		ConfigPath:        configPath,
		ControlListen:     "127.0.0.1:0",
		ControlToken:      serverTestToken,
		Logger:            log.New(io.Discard, "", 0),
		PollInterval:      20 * time.Millisecond,
		StatusTimeout:     time.Second,
		ValidateInterface: validServerInterface,
		NewBackend: func(bind.InterfaceInfo, config.Config, string, *log.Logger) runtime.Backend {
			return backend
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})
	if err := app.StartControl(); err != nil {
		t.Fatal(err)
	}
	if err := app.StartRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}

	conn := rawServerSOCKSConn(t, proxyAddr)
	if version, method := serverSocksGreeting(t, conn, 0); version != 5 || method != 0 {
		t.Fatalf("SOCKS greeting = %d/%d", version, method)
	}
	if code := serverSocksConnect(t, conn, "short", 80); code != 0 {
		t.Fatalf("SOCKS CONNECT reply = %d, want 0", code)
	}
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: short\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("HTTP response through SOCKS = %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "fallback-ok" {
		t.Fatalf("fallback response = %d %q", resp.StatusCode, body)
	}
	backend.planCallsMu.Lock()
	calls := append([]string(nil), backend.planCalls...)
	backend.planCallsMu.Unlock()
	if len(calls) < 2 || calls[0] != "short:80" || calls[1] != "short.tail.example.ts.net:80" {
		t.Fatalf("plan calls = %v, want short then MagicDNS FQDN", calls)
	}
}
