package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
	"github.com/Gitidmask/tailnet/core/internal/secure"
	"github.com/Gitidmask/tailnet/core/internal/securestate"
	"github.com/Gitidmask/tailnet/core/internal/security"
)

func rawControlRequest(t *testing.T, app *App, method, path, body, adminToken string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+app.ControlAddress()+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+serverTestToken)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if adminToken != "" {
		req.Header.Set(testAdminHeader, adminToken)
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

func setupServerAdmin(t *testing.T, app *App, password string) string {
	t.Helper()
	code, raw := rawControlRequest(t, app, http.MethodPost, "/api/admin/setup",
		`{"password":`+mustJSON(t, password)+`}`, "")
	if code != http.StatusOK {
		t.Fatalf("setup admin = %d: %s", code, raw)
	}
	var response struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Token == "" {
		t.Fatalf("setup admin response = %q, %v", raw, err)
	}
	return response.Token
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func newSecurityServer(t *testing.T, dataDir, configPath string, tracker *backendTracker) *App {
	t.Helper()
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
	return app
}

func TestServerMigratesLegacyConfigAndStateWithoutPasswordPrompt(t *testing.T) {
	dataDir := t.TempDir()
	configPath := config.ConfigPath(dataDir)
	proxyAddr := freeServerAddr(t)
	legacyConfig := `{"interfaceName":"Ethernet","listenAddr":` + mustJSON(t, proxyAddr) + `,"authKey":"tskey-legacy-secret"}`
	if err := os.WriteFile(configPath, []byte(legacyConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(dataDir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyState := []byte(`{"_current":"bm9kZS1zZWNyZXQ="}`)
	if err := os.WriteFile(securestate.Path(stateDir), legacyState, 0o600); err != nil {
		t.Fatal(err)
	}

	local := newServerFakeLocal()
	tracker := &backendTracker{local: local}
	app := newSecurityServer(t, dataDir, configPath, tracker)
	if app.PasswordConfigured() {
		t.Fatal("PasswordConfigured() = true, migration must not force a password prompt")
	}
	cfg, _, _ := app.Settings()
	if cfg.InterfaceName != "Ethernet" || cfg.AuthKey != "tskey-legacy-secret" {
		t.Fatalf("migrated settings = %+v", cfg)
	}
	if err := app.StartRuntime(context.Background()); err != nil {
		t.Fatalf("StartRuntime() after migration = %v", err)
	}

	rawConfig, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !secure.IsSealed(rawConfig) || bytes.Contains(rawConfig, []byte("tskey-legacy-secret")) {
		t.Fatalf("config was not encrypted: %s", rawConfig)
	}
	backupConfig, err := os.ReadFile(configPath + config.LegacyBackupSuffix)
	if err != nil {
		t.Fatalf("config backup missing: %v", err)
	}
	if !secure.IsSealed(backupConfig) || bytes.Contains(backupConfig, []byte("tskey-legacy-secret")) {
		t.Fatalf("config backup was not encrypted: %s", backupConfig)
	}
	rawState, err := os.ReadFile(securestate.Path(stateDir))
	if err != nil {
		t.Fatal(err)
	}
	if !secure.IsSealed(rawState) || bytes.Contains(rawState, []byte("bm9kZS1zZWNyZXQ=")) {
		t.Fatalf("state was not encrypted: %s", rawState)
	}
	rawStateBackup, err := os.ReadFile(securestate.BackupPath(stateDir))
	if err != nil {
		t.Fatalf("state backup missing: %v", err)
	}
	if !secure.IsSealed(rawStateBackup) {
		t.Fatalf("state backup was not encrypted: %s", rawStateBackup)
	}
	vault, err := secure.OpenVault(dataDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	stateKey, err := vault.DeriveExistingKey("state")
	if err != nil {
		t.Fatal(err)
	}
	stateStore, err := securestate.Open(stateDir, stateKey)
	if err != nil {
		t.Fatal(err)
	}
	stateValue, err := stateStore.ReadState("_current")
	if err != nil || string(stateValue) != "node-secret" {
		t.Fatalf("migrated state = %q, %v", stateValue, err)
	}

	if err := app.StartControl(); err != nil {
		t.Fatal(err)
	}
	code, raw := rawControlRequest(t, app, http.MethodGet, "/api/status", "", "")
	if code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", code, raw)
	}
	if bytes.Contains(raw, []byte("tskey-legacy-secret")) {
		t.Fatalf("status leaked authKey: %s", raw)
	}
	var status struct {
		Config  config.Config         `json:"config"`
		Secrets config.SecretPresence `json:"secrets"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatal(err)
	}
	if status.Config.InterfaceName != "Ethernet" || status.Config.AuthKey != "" || !status.Secrets.AuthKey {
		t.Fatalf("redacted status = %+v", status)
	}
}

func TestServerRestartUsesEncryptedVaultWithoutAdminPrompt(t *testing.T) {
	dataDir := t.TempDir()
	configPath := config.ConfigPath(dataDir)
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = freeServerAddr(t)
	cfg.AuthKey = "tskey-restart-secret"
	if err := config.Save(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	first := newSecurityServer(t, dataDir, configPath, &backendTracker{local: newServerFakeLocal()})
	if err := first.StartControl(); err != nil {
		t.Fatal(err)
	}
	setupServerAdmin(t, first, "restart-password-123")
	if err := first.StartRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := first.Shutdown(ctx); err != nil {
		cancel()
		t.Fatalf("first Shutdown() = %v", err)
	}
	cancel()

	second := newSecurityServer(t, dataDir, configPath, &backendTracker{local: newServerFakeLocal()})
	if !second.PasswordConfigured() {
		t.Fatal("second instance did not load configured administrator password")
	}
	if err := second.StartRuntime(context.Background()); err != nil {
		t.Fatalf("second StartRuntime() without password prompt = %v", err)
	}
	got, _, _ := second.Settings()
	if got.InterfaceName != "Ethernet" || got.AuthKey != "tskey-restart-secret" {
		t.Fatalf("second settings = %+v", got)
	}
}

func TestServerResetSecurityClearsConfigStateAndPassword(t *testing.T) {
	dataDir := t.TempDir()
	configPath := config.ConfigPath(dataDir)
	proxyAddr := freeServerAddr(t)
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = proxyAddr
	cfg.AuthKey = "tskey-reset-secret"
	if err := config.Save(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(dataDir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(securestate.Path(stateDir), []byte(`{"_current":"bm9kZS1zZWNyZXQ="}`), 0o600); err != nil {
		t.Fatal(err)
	}

	tracker := &backendTracker{local: newServerFakeLocal()}
	app := newSecurityServer(t, dataDir, configPath, tracker)
	if err := app.StartRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := app.StartControl(); err != nil {
		t.Fatal(err)
	}
	adminToken := setupServerAdmin(t, app, "reset-password-123")

	code, raw := rawControlRequest(t, app, http.MethodPost, "/api/admin/reset", `{"confirm":"RESET"}`, "")
	if code != http.StatusOK {
		t.Fatalf("reset = %d: %s", code, raw)
	}
	for _, path := range []string{
		configPath,
		configPath + config.LegacyBackupSuffix,
		security.SecurityPath(dataDir),
		securestate.Path(stateDir),
		securestate.BackupPath(stateDir),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s remained after reset: %v", path, err)
		}
	}
	if app.PasswordConfigured() {
		t.Fatal("PasswordConfigured() = true after reset")
	}
	got, _, _ := app.Settings()
	if got.InterfaceName != "" || got.AuthKey != "" {
		t.Fatalf("settings after reset = %+v", got)
	}
	status, err := app.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != runtime.StateUnconfigured {
		t.Fatalf("state after reset = %q, want unconfigured", status.State)
	}
	req := validRequestForTest(t, app, http.MethodPut, "/api/settings", `{"interfaceName":"Ethernet"}`)
	req.Header.Set(testAdminHeader, adminToken)
	resp, err := testHTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("PUT with old admin token after reset = %d, want 403", resp.StatusCode)
	}
}

func TestServerTamperedOrPlaintextConfigFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = freeServerAddr(t)
	cfg.AuthKey = "tskey-original"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-4] ^= 1
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	tracker := &backendTracker{local: newServerFakeLocal()}
	app := newSecurityServer(t, filepath.Dir(path), path, tracker)
	got, _, _ := app.Settings()
	if got.InterfaceName != "" || got.AuthKey != "" {
		t.Fatalf("tampered config was loaded: %+v", got)
	}
	if err := app.StartRuntime(context.Background()); err == nil {
		t.Fatal("StartRuntime(tampered config) = nil, want error")
	}
	if len(tracker.snapshot()) != 0 {
		t.Fatal("tampered config started backend")
	}
	status, err := app.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status.Error, "config") {
		t.Fatalf("status error = %q, want config error", status.Error)
	}
}

func TestServerPlaintextConfigOverwriteFailsClosed(t *testing.T) {
	dataDir := t.TempDir()
	path := config.ConfigPath(dataDir)
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.ListenAddr = freeServerAddr(t)
	cfg.AuthKey = "tskey-original"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"interfaceName":"WLAN","allowPublic":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	tracker := &backendTracker{local: newServerFakeLocal()}
	app := newSecurityServer(t, dataDir, path, tracker)
	got, _, _ := app.Settings()
	if got.InterfaceName != "" || got.AllowPublic {
		t.Fatalf("plaintext overwrite was loaded: %+v", got)
	}
	if err := app.StartRuntime(context.Background()); err == nil {
		t.Fatal("StartRuntime(plaintext overwrite) = nil, want error")
	}
	if len(tracker.snapshot()) != 0 {
		t.Fatal("plaintext overwrite started backend")
	}
}

func validRequestForTest(t *testing.T, app *App, method, path, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, "http://"+app.ControlAddress()+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+serverTestToken)
	req.Header.Set("Content-Type", "application/json")
	return req
}
