package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"
	"github.com/metacubex/tailscale/types/key"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
)

const serverTestToken = "server-test-token"
const testAdminPassword = "test-admin-password-123"
const testAdminHeader = "X-Tailnet-Admin-Token"

var testAdminTokens sync.Map

var testHTTPClient = &http.Client{
	Transport: &http.Transport{Proxy: nil},
	Timeout:   5 * time.Second,
}

type serverFakeLocal struct {
	mu sync.Mutex

	status *ipnstate.Status
	derp   *tailcfg.DERPMap

	edits       []*ipn.MaskedPrefs
	loginCalls  int
	logoutCalls int
	pingCalls   int
	pingResult  *ipnstate.PingResult
}

func newServerFakeLocal() *serverFakeLocal {
	peerKey := key.NewNode().Public()
	return &serverFakeLocal{
		status: &ipnstate.Status{
			BackendState:   "Running",
			MagicDNSSuffix: "tail.example.ts.net",
			TailscaleIPs: []netip.Addr{
				netip.MustParseAddr("100.64.0.1"),
				netip.MustParseAddr("fd7a:115c:a1e0::1"),
			},
			Health: []string{},
			Self:   &ipnstate.PeerStatus{HostName: "live-host"},
			Peer: map[key.NodePublic]*ipnstate.PeerStatus{
				peerKey: {
					HostName:       "peer",
					DNSName:        "peer.tail.example.ts.net.",
					OS:             "linux",
					Online:         true,
					TailscaleIPs:   []netip.Addr{netip.MustParseAddr("100.64.0.2")},
					ExitNodeOption: true,
				},
			},
		},
		derp: &tailcfg.DERPMap{Regions: map[int]*tailcfg.DERPRegion{
			1: {RegionID: 1, RegionCode: "lax", RegionName: "Los Angeles"},
		}},
		pingResult: &ipnstate.PingResult{
			LatencySeconds: 0.0124,
			Endpoint:       "198.51.100.2:41641",
			DERPRegionCode: "lax",
		},
	}
}

func (f *serverFakeLocal) Status(context.Context) (*ipnstate.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := *f.status
	return &copied, nil
}

func (f *serverFakeLocal) CurrentDERPMap(context.Context) (*tailcfg.DERPMap, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.derp, nil
}

func (f *serverFakeLocal) EditPrefs(_ context.Context, prefs *ipn.MaskedPrefs) (*ipn.Prefs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := *prefs
	f.edits = append(f.edits, &copied)
	return &ipn.Prefs{}, nil
}

func (f *serverFakeLocal) StartLoginInteractive(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loginCalls++
	return nil
}

func (f *serverFakeLocal) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logoutCalls++
	return nil
}

func (f *serverFakeLocal) Ping(context.Context, netip.Addr, tailcfg.PingType) (*ipnstate.PingResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pingCalls++
	return f.pingResult, nil
}

func (f *serverFakeLocal) editCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.edits)
}

func (f *serverFakeLocal) lastEdit() *ipn.MaskedPrefs {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.edits) == 0 {
		return nil
	}
	return f.edits[len(f.edits)-1]
}

type serverFakeBackend struct {
	local    runtime.LocalClient
	dialAddr string

	planAddr netip.AddrPort
	planVia  bool

	starts atomic.Int32
	closes atomic.Int32
}

func (f *serverFakeBackend) Start() error {
	f.starts.Add(1)
	return nil
}

func (f *serverFakeBackend) Close() error {
	f.closes.Add(1)
	return nil
}

func (f *serverFakeBackend) LocalClient() (runtime.LocalClient, error) {
	return f.local, nil
}

func (f *serverFakeBackend) Plan(context.Context, string, string) (netip.AddrPort, bool, error) {
	return f.planAddr, f.planVia, nil
}

func (f *serverFakeBackend) Dial(ctx context.Context, network, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, f.dialAddr)
}

type backendTracker struct {
	mu       sync.Mutex
	backends []*serverFakeBackend
	local    *serverFakeLocal
	dialAddr string
}

func (t *backendTracker) factory(bind.InterfaceInfo, config.Config, string, *log.Logger) runtime.Backend {
	backend := &serverFakeBackend{
		local:    t.local,
		dialAddr: t.dialAddr,
		planAddr: netip.MustParseAddrPort("203.0.113.10:80"),
		planVia:  false,
	}
	t.mu.Lock()
	t.backends = append(t.backends, backend)
	t.mu.Unlock()
	return backend
}

func (t *backendTracker) snapshot() []*serverFakeBackend {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*serverFakeBackend(nil), t.backends...)
}

func validServerInterface(string) (bind.InterfaceInfo, error) {
	return bind.InterfaceInfo{
		Name:      "Ethernet",
		Index:     12,
		Addresses: []string{"192.168.1.20/24"},
		Up:        true,
	}, nil
}

type appFixture struct {
	app        *App
	dataDir    string
	configPath string
	local      *serverFakeLocal
	tracker    *backendTracker
}

func newAppFixture(t *testing.T, cfg config.Config, writeConfig bool, upstreamAddr string) *appFixture {
	t.Helper()
	dataDir := t.TempDir()
	configPath := config.ConfigPath(dataDir)
	if writeConfig {
		if err := config.Save(configPath, cfg); err != nil {
			t.Fatal(err)
		}
	}
	local := newServerFakeLocal()
	tracker := &backendTracker{
		local:    local,
		dialAddr: upstreamAddr,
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
	return &appFixture{
		app:        app,
		dataDir:    dataDir,
		configPath: configPath,
		local:      local,
		tracker:    tracker,
	}
}

func (f *appFixture) startControl(t *testing.T) {
	t.Helper()
	if err := f.app.StartControl(); err != nil {
		t.Fatalf("StartControl() = %v", err)
	}
}

func (f *appFixture) startRuntime(t *testing.T) error {
	t.Helper()
	return f.app.StartRuntime(context.Background())
}

func controlCall(t *testing.T, app *App, method, path, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+app.ControlAddress()+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+serverTestToken)
	req.Header.Set(testAdminHeader, testAdminTokenFor(t, app))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := testHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func testAdminTokenFor(t *testing.T, app *App) string {
	t.Helper()
	if token, ok := testAdminTokens.Load(app); ok {
		return token.(string)
	}
	var token string
	var err error
	if app.PasswordConfigured() {
		token, _, err = app.UnlockAdmin(testAdminPassword)
	} else {
		token, _, err = app.SetupAdminPassword(testAdminPassword)
	}
	if err != nil {
		t.Fatalf("configure test administrator password: %v", err)
	}
	testAdminTokens.Store(app, token)
	t.Cleanup(func() { testAdminTokens.Delete(app) })
	return token
}

func decodeStatus(t *testing.T, data []byte) runtime.Status {
	t.Helper()
	var status runtime.Status
	if err := json.Unmarshal(data, &status); err != nil {
		t.Fatalf("decode status: %v: %q", err, data)
	}
	return status
}

func getStatus(t *testing.T, app *App) runtime.Status {
	t.Helper()
	code, data := controlCall(t, app, http.MethodGet, "/api/status", "")
	if code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", code, data)
	}
	return decodeStatus(t, data)
}

func putStatus(t *testing.T, app *App, patch string) (int, runtime.Status, []byte) {
	t.Helper()
	code, data := controlCall(t, app, http.MethodPut, "/api/settings", patch)
	if code != http.StatusOK {
		return code, runtime.Status{}, data
	}
	var wrapper struct {
		Status runtime.Status `json:"status"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		t.Fatalf("decode PUT settings: %v: %q", err, data)
	}
	return code, wrapper.Status, data
}

func TestAppUnconfiguredStartsControlAndShutsDown(t *testing.T) {
	fixture := newAppFixture(t, config.Default(), false, "")
	fixture.startControl(t)

	code, data := controlCall(t, fixture.app, http.MethodGet, "/api/health", "")
	if code != http.StatusOK {
		t.Fatalf("health = %d: %s", code, data)
	}
	if err := fixture.startRuntime(t); err != nil {
		t.Fatalf("StartRuntime(unconfigured) = %v", err)
	}
	if len(fixture.tracker.snapshot()) != 0 {
		t.Fatal("unconfigured app started a backend")
	}
	status := getStatus(t, fixture.app)
	if status.State != runtime.StateUnconfigured {
		t.Fatalf("State = %q, want unconfigured", status.State)
	}
	if status.Proxy.Listening || status.Proxy.Address != config.DefaultListenAddr {
		t.Fatalf("Proxy = %+v", status.Proxy)
	}
	if status.Interface.Name != "" || status.Interface.Available {
		t.Fatalf("Interface = %+v", status.Interface)
	}
	if !reflect.DeepEqual(status.Config, config.Default()) || status.DataDir != fixture.dataDir ||
		status.ConfigPath != fixture.configPath || status.Version != config.Version {
		t.Fatalf("metadata = %+v", status)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	controlAddr := fixture.app.ControlAddress()
	if err := fixture.app.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	select {
	case <-fixture.app.Done():
	default:
		t.Fatal("Done channel not closed after Shutdown")
	}
	if _, err := net.DialTimeout("tcp", controlAddr, 200*time.Millisecond); err == nil {
		t.Fatal("control API still listening after Shutdown")
	}
}

func TestAppInvalidConfigStillStartsControlAndCanBeFixed(t *testing.T) {
	t.Run("validation error", func(t *testing.T) {
		cfg := config.Default()
		cfg.InterfaceName = "Ethernet"
		cfg.ListenAddr = "0.0.0.0:7891"
		fixture := newAppFixture(t, cfg, true, "")
		fixture.startControl(t)
		status := getStatus(t, fixture.app)
		if status.State != runtime.StateFailed || !strings.Contains(status.Error, "listenAddr") {
			t.Fatalf("invalid startup status = %+v", status)
		}
		if status.Proxy.Listening {
			t.Fatal("invalid config started proxy")
		}
		if err := fixture.startRuntime(t); err == nil {
			t.Fatal("StartRuntime(invalid) = nil, want error")
		}
		if len(fixture.tracker.snapshot()) != 0 {
			t.Fatal("invalid config started backend")
		}

		listenAddr := freeServerAddr(t)
		code, got, raw := putStatus(t, fixture.app, fmt.Sprintf(`{"listenAddr":%q,"allowPublic":true}`, listenAddr))
		if code != http.StatusOK {
			t.Fatalf("PUT fix = %d: %s", code, raw)
		}
		if got.State != runtime.StateRunning || got.Error != "" || !got.Proxy.Listening || got.Proxy.Address != listenAddr {
			t.Fatalf("status after fix = %+v", got)
		}
		if len(fixture.tracker.snapshot()) != 1 {
			t.Fatalf("backends after fix = %d, want 1", len(fixture.tracker.snapshot()))
		}
		onDisk, err := config.Load(fixture.configPath)
		if err != nil {
			t.Fatal(err)
		}
		if onDisk.ListenAddr != listenAddr || !onDisk.AllowPublic {
			t.Fatalf("disk config after fix = %+v", onDisk)
		}
	})

	t.Run("malformed JSON file", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := os.WriteFile(config.ConfigPath(dataDir), []byte(`{"listenAddr":`), 0o600); err != nil {
			t.Fatal(err)
		}
		fixture := newAppFixtureWithConfigFile(t, dataDir, "")
		fixture.startControl(t)
		status := getStatus(t, fixture.app)
		if status.State != runtime.StateUnconfigured || !strings.Contains(status.Error, "parse config") {
			t.Fatalf("malformed config status = %+v", status)
		}
		listenAddr := freeServerAddr(t)
		code, got, raw := putStatus(t, fixture.app, fmt.Sprintf(`{"interfaceName":"Ethernet","listenAddr":%q}`, listenAddr))
		if code != http.StatusOK || got.State != runtime.StateRunning || got.Error != "" {
			t.Fatalf("fix malformed config = %d status=%+v body=%s", code, got, raw)
		}
	})
}

func newAppFixtureWithConfigFile(t *testing.T, dataDir, upstreamAddr string) *appFixture {
	t.Helper()
	configPath := config.ConfigPath(dataDir)
	local := newServerFakeLocal()
	tracker := &backendTracker{local: local, dialAddr: upstreamAddr}
	app, err := New(Options{
		DataDir:           dataDir,
		ConfigPath:        configPath,
		ControlListen:     "127.0.0.1:0",
		ControlToken:      serverTestToken,
		Logger:            log.New(io.Discard, "", 0),
		PollInterval:      20 * time.Millisecond,
		StatusTimeout:     time.Second,
		ValidateInterface: validServerInterface,
		NewBackend:        tracker.factory,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = app.Shutdown(ctx)
	})
	return &appFixture{
		app:        app,
		dataDir:    dataDir,
		configPath: configPath,
		local:      local,
		tracker:    tracker,
	}
}

func TestAppSettingsApplyCategories(t *testing.T) {
	upstreamHits := atomic.Int32{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		_, _ = io.WriteString(w, "through-proxy")
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)

	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = freeServerAddr(t)
	fixture := newAppFixture(t, cfg, true, upstreamURL.Host)
	fixture.startControl(t)
	if err := fixture.startRuntime(t); err != nil {
		t.Fatalf("StartRuntime() = %v", err)
	}
	firstBackend := fixture.tracker.snapshot()[0]
	status := getStatus(t, fixture.app)
	if status.State != runtime.StateRunning || !status.Proxy.Listening || status.Proxy.Address != cfg.ListenAddr {
		t.Fatalf("initial status = %+v", status)
	}

	proxyClient := newProxyClient(t, cfg.ListenAddr)
	resp, err := proxyClient.Get("http://public.example/")
	if err != nil {
		t.Fatalf("denied proxy request = %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("public denied status = %d, want 403", resp.StatusCode)
	}

	code, got, raw := putStatus(t, fixture.app, `{"allowPublic":true}`)
	if code != http.StatusOK || got.State != runtime.StateRunning || !got.Config.AllowPublic {
		t.Fatalf("enable allowPublic = %d %+v %s", code, got, raw)
	}
	if len(fixture.tracker.snapshot()) != 1 || firstBackend.closes.Load() != 0 {
		t.Fatal("allowPublic change restarted runtime")
	}
	resp, err = proxyClient.Get("http://public.example/")
	if err != nil {
		t.Fatalf("allowed proxy request = %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "through-proxy" {
		t.Fatalf("allowed proxy response = %d %q", resp.StatusCode, body)
	}
	if upstreamHits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1", upstreamHits.Load())
	}

	code, raw = controlCall(t, fixture.app, http.MethodPut, "/api/settings", `{"listenAddr":"0.0.0.0:9999"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid listenAddr PUT = %d, want 400: %s", code, raw)
	}

	secondAddr := freeServerAddr(t)
	code, got, raw = putStatus(t, fixture.app, fmt.Sprintf(`{"listenAddr":%q}`, secondAddr))
	if code != http.StatusOK || !got.Proxy.Listening || got.Proxy.Address != secondAddr || got.State != runtime.StateRunning {
		t.Fatalf("listenAddr rebind = %d %+v %s", code, got, raw)
	}
	if len(fixture.tracker.snapshot()) != 1 {
		t.Fatal("listenAddr change restarted runtime")
	}
	if _, err := net.DialTimeout("tcp", cfg.ListenAddr, 200*time.Millisecond); err == nil {
		t.Fatal("old proxy address still accepts after rebind")
	}
	conn, err := net.DialTimeout("tcp", secondAddr, time.Second)
	if err != nil {
		t.Fatalf("new proxy address not listening: %v", err)
	}
	conn.Close()

	code, got, raw = putStatus(t, fixture.app, `{"hostname":"new-hostname"}`)
	if code != http.StatusOK || got.State != runtime.StateRunning || got.Config.Hostname != "new-hostname" {
		t.Fatalf("hostname restart = %d %+v %s", code, got, raw)
	}
	backends := fixture.tracker.snapshot()
	if len(backends) != 2 || firstBackend.closes.Load() != 1 || backends[1].starts.Load() != 1 {
		t.Fatalf("hostname backend lifecycle = count %d, closes %d", len(backends), firstBackend.closes.Load())
	}

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	code, got, raw = putStatus(t, fixture.app, fmt.Sprintf(`{"listenAddr":%q}`, occupied.Addr().String()))
	if code != http.StatusOK {
		t.Fatalf("occupied port PUT = %d, want 200: %s", code, raw)
	}
	if got.State != runtime.StateFailed || got.Proxy.Listening || got.Proxy.Error == "" || got.Error == "" {
		t.Fatalf("occupied port status = %+v", got)
	}
	thirdAddr := freeServerAddr(t)
	code, got, raw = putStatus(t, fixture.app, fmt.Sprintf(`{"listenAddr":%q}`, thirdAddr))
	if code != http.StatusOK || got.State != runtime.StateRunning || !got.Proxy.Listening || got.Proxy.Error != "" {
		t.Fatalf("rebind after failure = %d %+v %s", code, got, raw)
	}
}

func TestAppExitNodeLoginLogoutPing(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = freeServerAddr(t)
	cfg.AuthKey = "tskey-server-secret"
	fixture := newAppFixture(t, cfg, true, "")
	fixture.startControl(t)
	if err := fixture.startRuntime(t); err != nil {
		t.Fatal(err)
	}
	backend := fixture.tracker.snapshot()[0]
	startupEdits := fixture.local.editCount()

	code, raw := controlCall(t, fixture.app, http.MethodPost, "/api/exit-node", `{"exitNode":"peer"}`)
	if code != http.StatusOK {
		t.Fatalf("exit-node = %d: %s", code, raw)
	}
	if len(fixture.tracker.snapshot()) != 1 || backend.closes.Load() != 0 {
		t.Fatal("exit-node endpoint restarted runtime")
	}
	if fixture.local.editCount() != startupEdits+1 {
		t.Fatalf("exit-node EditPrefs calls = %d, want %d", fixture.local.editCount(), startupEdits+1)
	}
	edit := fixture.local.lastEdit()
	if !edit.ExitNodeIPSet || edit.ExitNodeIP != netip.MustParseAddr("100.64.0.2") {
		t.Fatalf("exit-node prefs = %+v", edit)
	}
	status := getStatus(t, fixture.app)
	if status.Config.ExitNode != "peer" {
		t.Fatalf("status exitNode = %q", status.Config.ExitNode)
	}

	code, raw = controlCall(t, fixture.app, http.MethodPost, "/api/ping", `{"address":"100.64.0.2"}`)
	if code != http.StatusOK {
		t.Fatalf("ping = %d: %s", code, raw)
	}
	var ping runtime.PingResult
	if err := json.Unmarshal(raw, &ping); err != nil {
		t.Fatal(err)
	}
	if ping.LatencyMS != 12 || !ping.Direct || ping.RelayName != "Los Angeles" {
		t.Fatalf("ping response = %+v", ping)
	}
	if fixture.local.pingCalls != 1 {
		t.Fatalf("ping calls = %d", fixture.local.pingCalls)
	}

	code, raw = controlCall(t, fixture.app, http.MethodPost, "/api/login", "")
	if code != http.StatusOK || fixture.local.loginCalls != 1 {
		t.Fatalf("login = %d calls=%d body=%s", code, fixture.local.loginCalls, raw)
	}
	code, raw = controlCall(t, fixture.app, http.MethodPost, "/api/logout", "")
	if code != http.StatusOK || fixture.local.logoutCalls != 1 {
		t.Fatalf("logout = %d calls=%d body=%s", code, fixture.local.logoutCalls, raw)
	}
	status = getStatus(t, fixture.app)
	if status.Config.AuthKey != "" {
		t.Fatalf("authKey after logout = %q", status.Config.AuthKey)
	}
	onDisk, err := config.Load(fixture.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.AuthKey != "" {
		t.Fatalf("disk authKey after logout = %q", onDisk.AuthKey)
	}
	code, raw = controlCall(t, fixture.app, http.MethodPost, "/api/ping", `{"address":"not-an-ip"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid ping = %d: %s", code, raw)
	}
}

func TestAppShutdownViaControlAPI(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = freeServerAddr(t)
	fixture := newAppFixture(t, cfg, true, "")
	fixture.startControl(t)
	if err := fixture.startRuntime(t); err != nil {
		t.Fatal(err)
	}
	backend := fixture.tracker.snapshot()[0]
	controlAddr := fixture.app.ControlAddress()

	code, raw := controlCall(t, fixture.app, http.MethodPost, "/api/shutdown", "")
	if code != http.StatusOK {
		t.Fatalf("shutdown = %d: %s", code, raw)
	}
	select {
	case <-fixture.app.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for shutdown")
	}
	if backend.closes.Load() != 1 {
		t.Fatalf("backend Close calls = %d, want 1", backend.closes.Load())
	}
	if _, err := net.DialTimeout("tcp", cfg.ListenAddr, 200*time.Millisecond); err == nil {
		t.Fatal("proxy still listening after shutdown")
	}
	if _, err := net.DialTimeout("tcp", controlAddr, 200*time.Millisecond); err == nil {
		t.Fatal("control API still listening after shutdown")
	}
}

func newProxyClient(t *testing.T, proxyAddr string) *http.Client {
	t.Helper()
	proxyURL, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: true,
		ForceAttemptHTTP2: false,
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 5 * time.Second}
}

func freeServerAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}
