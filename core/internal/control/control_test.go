package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
	"github.com/Gitidmask/tailnet/core/internal/security"
)

const testControlToken = "test-control-token"
const testAdminToken = "test-admin-token"
const testControlPort = 8080

type fakeService struct {
	mu sync.Mutex

	interfaces    []bind.InterfaceInfo
	interfacesErr error

	status    *runtime.Status
	statusErr error

	settingsConfig     config.Config
	settingsDataDir    string
	settingsConfigPath string

	updateCalls  []config.Patch
	updateStatus *runtime.Status
	updateErr    error

	loginCalls int
	loginErr   error

	logoutCalls int
	logoutErr   error

	exitNodeCalls  []string
	exitNodeStatus *runtime.Status
	exitNodeErr    error

	pingCalls  []netip.Addr
	pingResult *runtime.PingResult
	pingErr    error

	shutdownCalls   atomic.Int32
	shutdownStarted chan struct{}
	shutdownRelease chan struct{}
	shutdownErr     error
}

type fakeAdmin struct {
	mu         sync.Mutex
	configured bool
	tokens     map[string]bool
	setupErr   error
	unlockErr  error
	resetErr   error
	resetCalls int
}

func newFakeAdmin() *fakeAdmin {
	return &fakeAdmin{tokens: map[string]bool{testAdminToken: true}}
}

func (f *fakeAdmin) PasswordConfigured() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.configured
}

func (f *fakeAdmin) SetupAdminPassword(password string) (string, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setupErr != nil {
		return "", time.Time{}, f.setupErr
	}
	if f.configured {
		return "", time.Time{}, security.ErrPasswordAlreadySet
	}
	if len(password) < 8 {
		return "", time.Time{}, security.ErrWeakPassword
	}
	f.configured = true
	token := "setup-admin-token"
	f.tokens[token] = true
	return token, time.Now().Add(5 * time.Minute), nil
}

func (f *fakeAdmin) UnlockAdmin(password string) (string, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unlockErr != nil {
		return "", time.Time{}, f.unlockErr
	}
	if !f.configured {
		return "", time.Time{}, security.ErrPasswordNotSet
	}
	if password != "correct-password" {
		return "", time.Time{}, security.ErrInvalidPassword
	}
	token := "unlocked-admin-token"
	f.tokens[token] = true
	return token, time.Now().Add(5 * time.Minute), nil
}

func (f *fakeAdmin) ValidateAdminToken(token string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tokens[token]
}

func (f *fakeAdmin) ResetSecurity(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resetCalls++
	if f.resetErr != nil {
		return f.resetErr
	}
	f.configured = false
	clear(f.tokens)
	return nil
}

func (f *fakeService) Interfaces() ([]bind.InterfaceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.interfaces, f.interfacesErr
}

func (f *fakeService) Status(context.Context) (*runtime.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, f.statusErr
}

func (f *fakeService) Settings() (config.Config, string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settingsConfig, f.settingsDataDir, f.settingsConfigPath
}

func (f *fakeService) UpdateSettings(_ context.Context, patch config.Patch) (*runtime.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateCalls = append(f.updateCalls, patch)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	if f.updateStatus != nil {
		return f.updateStatus, nil
	}
	return f.status, nil
}

func (f *fakeService) Login(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loginCalls++
	return f.loginErr
}

func (f *fakeService) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logoutCalls++
	return f.logoutErr
}

func (f *fakeService) SetExitNode(_ context.Context, value string) (*runtime.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exitNodeCalls = append(f.exitNodeCalls, value)
	if f.exitNodeErr != nil {
		return nil, f.exitNodeErr
	}
	if f.exitNodeStatus != nil {
		return f.exitNodeStatus, nil
	}
	return f.status, nil
}

func (f *fakeService) Ping(_ context.Context, address netip.Addr) (*runtime.PingResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pingCalls = append(f.pingCalls, address)
	if f.pingErr != nil {
		return nil, f.pingErr
	}
	return f.pingResult, nil
}

func (f *fakeService) Shutdown(context.Context) error {
	f.shutdownCalls.Add(1)
	if f.shutdownStarted != nil {
		select {
		case f.shutdownStarted <- struct{}{}:
		default:
		}
	}
	if f.shutdownRelease != nil {
		<-f.shutdownRelease
	}
	return f.shutdownErr
}

func sampleStatus() *runtime.Status {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.AllowPublic = true
	return &runtime.Status{
		State:          runtime.StateRunning,
		BackendState:   "Running",
		Error:          "",
		AuthURL:        "https://login.example/auth",
		Hostname:       "live-host",
		Addresses:      []string{"100.64.0.1"},
		MagicDNSSuffix: "tail.example.ts.net",
		Online:         true,
		Health:         []string{},
		Routes:         []string{"10.0.0.0/24"},
		Peers: []runtime.Peer{{
			Hostname:  "peer",
			OS:        "windows",
			Online:    true,
			Active:    true,
			Direct:    true,
			Relay:     "lax",
			RelayName: "Los Angeles",
			Addresses: []string{"100.64.0.2"},
		}},
		Config: cfg,
		Proxy: runtime.ProxyStatus{
			Listening: true,
			Address:   "127.0.0.1:7891",
		},
		Interface: runtime.InterfaceStatus{
			Name:      "Ethernet",
			Index:     12,
			Available: true,
		},
		DataDir:    `D:\data`,
		ConfigPath: `D:\data\config.json`,
		Version:    config.Version,
	}
}

func newFakeHandler(service *fakeService) http.Handler {
	if service == nil {
		service = &fakeService{status: sampleStatus()}
	}
	return NewHandler(service, newFakeAdmin(), testControlToken, testControlPort, log.New(io.Discard, "", 0))
}

func validRequest(method, target string, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Authorization", "Bearer "+testControlToken)
	req.Header.Set(AdminTokenHeader, testAdminToken)
	return req
}

func serveRequest(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("response is not JSON: %v: %q", err, rec.Body.String())
	}
	return decoded
}

func assertErrorResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantSubstring string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body=%q", rec.Code, wantStatus, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	body := decodeBody(t, rec)
	message, _ := body["error"].(string)
	if message == "" {
		t.Fatalf("error response missing error string: %v", body)
	}
	if wantSubstring != "" && !strings.Contains(message, wantSubstring) {
		t.Fatalf("error = %q, want substring %q", message, wantSubstring)
	}
}

func TestHealthAndSecurityChecks(t *testing.T) {
	service := &fakeService{status: sampleStatus()}
	handler := newFakeHandler(service)

	rec := serveRequest(handler, validRequest(http.MethodGet, "/api/health", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%q", rec.Code, rec.Body.String())
	}
	var health struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if !health.OK || health.Version != config.Version {
		t.Fatalf("health = %+v", health)
	}

	req := validRequest(http.MethodGet, "/api/health", "")
	req.Header.Del("Authorization")
	assertErrorResponse(t, serveRequest(handler, req), http.StatusUnauthorized, "")

	req = validRequest(http.MethodGet, "/api/health", "")
	req.Header.Set("Authorization", "Bearer wrong")
	assertErrorResponse(t, serveRequest(handler, req), http.StatusUnauthorized, "")

	req = validRequest(http.MethodGet, "/api/health", "")
	req.Header["Authorization"] = []string{"Bearer " + testControlToken, "Bearer " + testControlToken}
	assertErrorResponse(t, serveRequest(handler, req), http.StatusUnauthorized, "")

	req = validRequest(http.MethodGet, "/api/health", "")
	req.Header.Set("Origin", "http://evil.example")
	assertErrorResponse(t, serveRequest(handler, req), http.StatusForbidden, "")

	req = validRequest(http.MethodGet, "/api/health", "")
	req.Header["Origin"] = []string{""}
	assertErrorResponse(t, serveRequest(handler, req), http.StatusForbidden, "")

	for _, host := range []string{"example.com:8080", "127.0.0.1:9999", "0.0.0.0:8080", "localhost", ""} {
		req = validRequest(http.MethodGet, "/api/health", "")
		req.Host = host
		assertErrorResponse(t, serveRequest(handler, req), http.StatusForbidden, "")
	}

	for _, host := range []string{"127.0.0.1:8080", "localhost:8080", "LOCALHOST:8080", "[::1]:8080"} {
		req = validRequest(http.MethodGet, "/api/health", "")
		req.Host = host
		rec = serveRequest(handler, req)
		if rec.Code != http.StatusOK {
			t.Errorf("Host %q status = %d, body=%q", host, rec.Code, rec.Body.String())
		}
	}

	rec = serveRequest(handler, validRequest(http.MethodGet, "/api/unknown", ""))
	assertErrorResponse(t, rec, http.StatusNotFound, "not found")
}

func TestInterfacesAndStatus(t *testing.T) {
	service := &fakeService{
		status: sampleStatus(),
		interfaces: []bind.InterfaceInfo{
			{Name: "Ethernet", Index: 12, Addresses: []string{"192.168.1.20/24"}, Up: true},
			{Name: "Loopback", Index: 1, Addresses: []string{"127.0.0.1/8"}, Up: true, Loopback: true},
		},
	}
	handler := newFakeHandler(service)

	rec := serveRequest(handler, validRequest(http.MethodGet, "/api/interfaces", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("interfaces status = %d", rec.Code)
	}
	var interfacesResponse struct {
		Interfaces []bind.InterfaceInfo `json:"interfaces"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &interfacesResponse); err != nil {
		t.Fatal(err)
	}
	if len(interfacesResponse.Interfaces) != 2 || interfacesResponse.Interfaces[0].Name != "Ethernet" {
		t.Fatalf("interfaces = %+v", interfacesResponse.Interfaces)
	}

	rec = serveRequest(handler, validRequest(http.MethodGet, "/api/status", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%q", rec.Code, rec.Body.String())
	}
	var gotStatus runtime.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &gotStatus); err != nil {
		t.Fatal(err)
	}
	if gotStatus.State != runtime.StateRunning || gotStatus.Hostname != "live-host" ||
		!gotStatus.Online || len(gotStatus.Peers) != 1 || gotStatus.Peers[0].RelayName != "Los Angeles" {
		t.Fatalf("status response = %+v", gotStatus)
	}
	if !reflect.DeepEqual(gotStatus.Config, service.status.Config) || gotStatus.Proxy.Address != "127.0.0.1:7891" ||
		gotStatus.Interface.Index != 12 || gotStatus.Version != config.Version {
		t.Fatalf("status nested fields = %+v", gotStatus)
	}

	service.mu.Lock()
	service.interfacesErr = errors.New("enumerate failed")
	service.statusErr = errors.New("status failed")
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodGet, "/api/interfaces", "")), http.StatusInternalServerError, "enumerate failed")
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodGet, "/api/status", "")), http.StatusInternalServerError, "status failed")
}

func TestSettingsGetPutValidationAndBodyLimit(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	service := &fakeService{
		status:             sampleStatus(),
		settingsConfig:     cfg,
		settingsDataDir:    `D:\data`,
		settingsConfigPath: `D:\data\config.json`,
	}
	handler := newFakeHandler(service)

	rec := serveRequest(handler, validRequest(http.MethodGet, "/api/settings", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings = %d body=%q", rec.Code, rec.Body.String())
	}
	var settings struct {
		Config     config.Config `json:"config"`
		DataDir    string        `json:"dataDir"`
		ConfigPath string        `json:"configPath"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(settings.Config, cfg) || settings.DataDir != `D:\data` || settings.ConfigPath != `D:\data\config.json` {
		t.Fatalf("settings response = %+v", settings)
	}

	rec = serveRequest(handler, validRequest(http.MethodPut, "/api/settings", `{"allowPublic":true,"listenAddr":"127.0.0.1:9000"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d body=%q", rec.Code, rec.Body.String())
	}
	body := decodeBody(t, rec)
	if _, ok := body["status"]; !ok {
		t.Fatalf("PUT response missing status wrapper: %v", body)
	}
	service.mu.Lock()
	if len(service.updateCalls) != 1 || service.updateCalls[0].AllowPublic == nil ||
		!*service.updateCalls[0].AllowPublic || service.updateCalls[0].ListenAddr == nil ||
		*service.updateCalls[0].ListenAddr != "127.0.0.1:9000" {
		t.Fatalf("UpdateSettings calls = %+v", service.updateCalls)
	}
	service.updateErr = &config.ValidationError{Errors: []config.FieldError{{Field: "listenAddr", Message: "invalid"}}}
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPut, "/api/settings", `{"listenAddr":"bad"}`)), http.StatusBadRequest, "listenAddr")

	service.mu.Lock()
	service.updateErr = errors.New("save config failed")
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPut, "/api/settings", `{"allowPublic":false}`)), http.StatusInternalServerError, "save config failed")

	for _, raw := range []string{
		`{`,
		`null`,
		`[]`,
		`{"unknownField":true}`,
		`{"allowPublic":null}`,
		`{"allowPublic":"yes"}`,
		`{} {}`,
		``,
	} {
		assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPut, "/api/settings", raw)), http.StatusBadRequest, "")
	}

	oversized := `{"allowPublic":true}` + strings.Repeat(" ", 1<<20)
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPut, "/api/settings", oversized)), http.StatusBadRequest, "too large")
}

func TestLoginLogoutMapping(t *testing.T) {
	service := &fakeService{status: sampleStatus()}
	handler := newFakeHandler(service)

	rec := serveRequest(handler, validRequest(http.MethodPost, "/api/login", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d body=%q", rec.Code, rec.Body.String())
	}
	if body := decodeBody(t, rec); body["ok"] != true {
		t.Fatalf("login body = %v", body)
	}
	if service.loginCalls != 1 {
		t.Fatalf("login calls = %d", service.loginCalls)
	}

	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/logout", ""))
	if rec.Code != http.StatusOK || service.logoutCalls != 1 {
		t.Fatalf("logout = %d calls=%d", rec.Code, service.logoutCalls)
	}

	service.mu.Lock()
	service.loginErr = runtime.ErrNotRunning
	service.logoutErr = runtime.ErrNotRunning
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/login", "")), http.StatusConflict, "not running")
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/logout", "")), http.StatusConflict, "not running")

	service.mu.Lock()
	service.loginErr = errors.New("login upstream broken")
	service.logoutErr = errors.New("logout upstream broken")
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/login", "")), http.StatusBadGateway, "login upstream broken")
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/logout", "")), http.StatusBadGateway, "logout upstream broken")
}

func TestExitNodeValidationAndMapping(t *testing.T) {
	service := &fakeService{status: sampleStatus()}
	handler := newFakeHandler(service)

	rec := serveRequest(handler, validRequest(http.MethodPost, "/api/exit-node", `{"exitNode":"peer-a"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("exit-node = %d body=%q", rec.Code, rec.Body.String())
	}
	if _, ok := decodeBody(t, rec)["status"]; !ok {
		t.Fatalf("exit-node response missing status")
	}
	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/exit-node", `{"exitNode":""}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear exit-node = %d body=%q", rec.Code, rec.Body.String())
	}
	service.mu.Lock()
	if len(service.exitNodeCalls) != 2 || service.exitNodeCalls[0] != "peer-a" || service.exitNodeCalls[1] != "" {
		t.Fatalf("exitNode calls = %v", service.exitNodeCalls)
	}
	service.mu.Unlock()

	for _, raw := range []string{
		`{"exitNode":"bad peer"}`,
		`{"exitNode":"auto:"}`,
		`{}`,
		`{"exitNode":null}`,
		`{"exitNode":5}`,
		`{"exitNode":"peer","extra":true}`,
	} {
		assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/exit-node", raw)), http.StatusBadRequest, "")
	}
	if len(service.exitNodeCalls) != 2 {
		t.Fatalf("invalid exit-node reached service: %v", service.exitNodeCalls)
	}

	service.mu.Lock()
	service.exitNodeErr = &config.ValidationError{Errors: []config.FieldError{{Field: "exitNode", Message: "rejected"}}}
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/exit-node", `{"exitNode":"peer-a"}`)), http.StatusBadRequest, "exitNode")

	service.mu.Lock()
	service.exitNodeErr = errors.New("apply prefs failed")
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/exit-node", `{"exitNode":"peer-a"}`)), http.StatusBadGateway, "apply prefs failed")
}

func TestPingValidationAndMapping(t *testing.T) {
	service := &fakeService{
		status: sampleStatus(),
		pingResult: &runtime.PingResult{
			LatencyMS: 12,
			Direct:    true,
			PeerRelay: "203.0.113.2:40000:vni:1",
			Relay:     "lax",
			RelayName: "Los Angeles",
		},
	}
	handler := newFakeHandler(service)
	rec := serveRequest(handler, validRequest(http.MethodPost, "/api/ping", `{"address":"100.64.0.2"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("ping = %d body=%q", rec.Code, rec.Body.String())
	}
	var result runtime.PingResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.LatencyMS != 12 || !result.Direct || result.Relay != "lax" || result.RelayName != "Los Angeles" {
		t.Fatalf("ping response = %+v", result)
	}
	if len(service.pingCalls) != 1 || service.pingCalls[0] != netip.MustParseAddr("100.64.0.2") {
		t.Fatalf("ping calls = %v", service.pingCalls)
	}

	for _, raw := range []string{
		`{"address":"not-an-ip"}`,
		`{"address":"100.64.0.2:80"}`,
		`{"address":"fe80::1%eth0"}`,
		`{"address":" 100.64.0.2"}`,
		`{"address":""}`,
		`{}`,
		`{"address":null}`,
		`{"address":"100.64.0.2","extra":true}`,
	} {
		assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/ping", raw)), http.StatusBadRequest, "")
	}
	if len(service.pingCalls) != 1 {
		t.Fatalf("invalid ping reached service: %v", service.pingCalls)
	}

	service.mu.Lock()
	service.pingErr = runtime.ErrNotRunning
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/ping", `{"address":"100.64.0.2"}`)), http.StatusConflict, "not running")

	service.mu.Lock()
	service.pingErr = errors.New("disco ping timed out")
	service.mu.Unlock()
	assertErrorResponse(t, serveRequest(handler, validRequest(http.MethodPost, "/api/ping", `{"address":"100.64.0.2"}`)), http.StatusBadGateway, "disco ping timed out")
}

func TestShutdownRespondsBeforeServiceReturns(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	service := &fakeService{
		status:          sampleStatus(),
		shutdownStarted: started,
		shutdownRelease: release,
	}
	handler := newFakeHandler(service)
	rec := serveRequest(handler, validRequest(http.MethodPost, "/api/shutdown", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("shutdown status = %d body=%q", rec.Code, rec.Body.String())
	}
	if body := decodeBody(t, rec); body["ok"] != true {
		t.Fatalf("shutdown body = %v", body)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("shutdown service was not invoked")
	}
	close(release)
	waitForAtomic(t, &service.shutdownCalls, 1)
}

func TestServerLifecycleAndLoopbackHost(t *testing.T) {
	service := &fakeService{status: sampleStatus()}
	server := NewServer(service, newFakeAdmin(), testControlToken, "127.0.0.1:0", log.New(io.Discard, "", 0))
	if err := server.Start(); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	addr := server.Addr()
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })

	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testControlToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("health request = %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health via server = %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, "http://"+addr+"/api/health", nil)
	req.Host = "localhost:" + portOf(t, addr)
	req.Header.Set("Authorization", "Bearer "+testControlToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("localhost health request = %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("localhost Host status = %d", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if _, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
		t.Fatal("control listener still accepts after Shutdown")
	}

	invalid := NewServer(service, newFakeAdmin(), testControlToken, "0.0.0.0:0", log.New(io.Discard, "", 0))
	if err := invalid.Start(); err == nil {
		t.Fatal("Start(non-loopback) = nil, want error")
	}
}

func portOf(t *testing.T, addr string) string {
	t.Helper()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func waitForAtomic(t *testing.T, value *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if value.Load() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("atomic value = %d, want >= %d", value.Load(), want)
}
