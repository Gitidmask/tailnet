package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

type observedControlRequest struct {
	method string
	path   string
	auth   string
	admin  string
}

func writeCLISession(t *testing.T, dataDir, control, token string) {
	t.Helper()
	vault, err := secure.OpenVault(dataDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{
		"control": control,
		"token":   token,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dataDir, "control.session.json")
	sealed, err := vault.Seal(controlSessionPurpose, path, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := secure.WriteFileAtomic(path, sealed, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestP1CLIStatusUsesBearerSessionAndPrintsRedactedJSON(t *testing.T) {
	const token = "cli-status-token-secret"
	const authKey = "tskey-status-secret-123"
	const proxyPassword = "status-proxy-password-456"
	var observed atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed.Store(observedControlRequest{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
		})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, `{
			"state":"running",
			"hostname":"cli-host",
			"online":true,
			"config":{
				"interfaceName":"Ethernet",
				"authKey":"`+authKey+`",
				"proxyAuth":{"username":"alice","password":"`+proxyPassword+`","passwordFile":""}
			}
		}`)
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	writeCLISession(t, dataDir, parsed.Host, token)
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")

	var stdout, stderr bytes.Buffer
	code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("status exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	got := observed.Load().(observedControlRequest)
	if got.method != http.MethodGet || got.path != "/api/status" {
		t.Fatalf("status request = %s %s, want GET /api/status", got.method, got.path)
	}
	if got.auth != "Bearer "+token {
		t.Fatalf("status Authorization = %q, want Bearer session token", got.auth)
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("status stdout is not JSON: %v: %q", err, stdout.String())
	}
	if payload["state"] != "running" || payload["hostname"] != "cli-host" {
		t.Fatalf("status payload = %#v", payload)
	}
	cfg, ok := payload["config"].(map[string]any)
	if !ok {
		t.Fatalf("status config = %#v, want object", payload["config"])
	}
	if cfg["authKey"] != "[redacted]" {
		t.Fatalf("status config.authKey = %#v, want [redacted]", cfg["authKey"])
	}
	proxyAuth, ok := cfg["proxyAuth"].(map[string]any)
	if !ok || proxyAuth["password"] != "[redacted]" {
		t.Fatalf("status config.proxyAuth = %#v, want password [redacted]", cfg["proxyAuth"])
	}
	if stderr.Len() != 0 {
		t.Fatalf("status stderr = %q, want empty", stderr.String())
	}
	combined := stdout.String() + stderr.String()
	for _, secret := range []string{token, authKey, proxyPassword} {
		if strings.Contains(combined, secret) {
			t.Fatalf("status output leaked secret %q: %q", secret, combined)
		}
	}
}

func TestControlSessionURLRejectsNonLoopbackHosts(t *testing.T) {
	for _, raw := range []string{
		"192.168.1.20:12345",
		"http://192.168.1.20:12345",
		"http://example.com:12345",
		"https://127.0.0.1:12345",
	} {
		if got, err := controlSessionURL(raw); err == nil {
			t.Fatalf("controlSessionURL(%q) = %q, want error", raw, got)
		}
	}
	for _, raw := range []string{
		"127.0.0.1:12345",
		"localhost:12345",
		"[::1]:12345",
	} {
		if _, err := controlSessionURL(raw); err != nil {
			t.Fatalf("controlSessionURL(%q) = %v, want nil", raw, err)
		}
	}
}

func TestP1CLIStatusUsesTAILNETDataDir(t *testing.T) {
	const token = "env-data-dir-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"state":"running"}`)
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	writeCLISession(t, dataDir, parsed.Host, token)
	t.Setenv("TAILNET_DATA_DIR", dataDir)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"status"}, &stdout, &stderr); code != 0 {
		t.Fatalf("status exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil || payload["state"] != "running" {
		t.Fatalf("status stdout = %q, err=%v", stdout.String(), err)
	}
	if strings.Contains(stdout.String()+stderr.String(), token) {
		t.Fatalf("status output leaked session token")
	}
}

func TestP1CLILogoutPostsWithBearerAndPrintsJSON(t *testing.T) {
	const token = "cli-logout-token-secret"
	const password = "cli-admin-password"
	const adminToken = "cli-admin-token"
	var observed atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/admin/unlock" {
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Errorf("unlock Authorization = %q", r.Header.Get("Authorization"))
			}
			var request struct {
				Password string `json:"password"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Password != password {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"error":"invalid administrator password"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"token":"`+adminToken+`","expiresAt":"2026-12-30T07:00:00Z"}`)
			return
		}
		observed.Store(observedControlRequest{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			admin:  r.Header.Get("X-Tailnet-Admin-Token"),
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	writeCLISession(t, dataDir, parsed.Host, token)

	var stdout, stderr bytes.Buffer
	if code := runWithInput(
		[]string{"logout", "--data-dir", dataDir},
		strings.NewReader(password+"\n"),
		&stdout,
		&stderr,
	); code != 0 {
		t.Fatalf("logout exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	got := observed.Load().(observedControlRequest)
	if got.method != http.MethodPost || got.path != "/api/logout" {
		t.Fatalf("logout request = %s %s, want POST /api/logout", got.method, got.path)
	}
	if got.auth != "Bearer "+token {
		t.Fatalf("logout Authorization = %q, want Bearer session token", got.auth)
	}
	if got.admin != adminToken {
		t.Fatalf("logout admin token = %q, want %q", got.admin, adminToken)
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil || payload["ok"] != true {
		t.Fatalf("logout stdout = %q, err=%v", stdout.String(), err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("logout stderr = %q, want empty", stderr.String())
	}
	for _, secret := range []string{token, password, adminToken} {
		if strings.Contains(stdout.String()+stderr.String(), secret) {
			t.Fatalf("logout output leaked secret %q", secret)
		}
	}
}

func TestP1CLIErrorsAreReadableAndDoNotLeakSession(t *testing.T) {
	const token = "cli-error-secret-token"

	t.Run("missing session", func(t *testing.T) {
		dataDir := t.TempDir()
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 {
			t.Fatal("status exit code = 0, want non-zero")
		}
		if stdout.Len() != 0 {
			t.Fatalf("status stdout = %q, want empty", stdout.String())
		}
		message := strings.ToLower(stderr.String())
		if !strings.Contains(message, "session") || !strings.Contains(message, "not found") {
			t.Fatalf("missing-session error is not clear: %q", stderr.String())
		}
	})

	t.Run("missing token in session", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dataDir, "control.session.json"),
			[]byte(`{"control":"127.0.0.1:12345"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("status code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		if !strings.Contains(strings.ToLower(stderr.String()), "session") {
			t.Fatalf("invalid-session error is not clear: %q", stderr.String())
		}
	})

	t.Run("corrupt session does not echo contents", func(t *testing.T) {
		dataDir := t.TempDir()
		corrupt := `{"control":"127.0.0.1:12345","token":"` + token + `"`
		if err := os.WriteFile(filepath.Join(dataDir, "control.session.json"), []byte(corrupt), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("status code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		if !strings.Contains(strings.ToLower(stderr.String()), "session") {
			t.Fatalf("corrupt-session error is not clear: %q", stderr.String())
		}
		if strings.Contains(stdout.String()+stderr.String(), token) {
			t.Fatalf("corrupt-session error leaked session token: %q", stderr.String())
		}
	})

	t.Run("stale session connection failure", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		parsed, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		server.Close()
		dataDir := t.TempDir()
		writeCLISession(t, dataDir, parsed.Host, token)
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("status code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		message := strings.ToLower(stderr.String())
		if !strings.Contains(message, "session") ||
			(!strings.Contains(message, "stale") && !strings.Contains(message, "unreachable") && !strings.Contains(message, "connect")) {
			t.Fatalf("stale-session error is not clear: %q", stderr.String())
		}
		if strings.Contains(stdout.String()+stderr.String(), token) {
			t.Fatalf("stale-session error leaked session token: %q", stderr.String())
		}
	})

	t.Run("logout 409 JSON error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/admin/unlock" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"token":"admin-token"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"tailnet runtime is not running"}`)
		}))
		defer server.Close()
		parsed, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		dataDir := t.TempDir()
		writeCLISession(t, dataDir, parsed.Host, token)
		var stdout, stderr bytes.Buffer
		code := runWithInput(
			[]string{"logout", "--data-dir", dataDir},
			strings.NewReader("admin-password\n"),
			&stdout,
			&stderr,
		)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("logout code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		message := stderr.String()
		if !strings.Contains(message, "409") || !strings.Contains(message, "tailnet runtime is not running") {
			t.Fatalf("logout 409 error is not readable: %q", message)
		}
		if strings.Contains(message, `{"error"`) {
			t.Fatalf("logout 409 error was not parsed into a message: %q", message)
		}
		if strings.Contains(stdout.String()+stderr.String(), token) {
			t.Fatalf("logout error leaked session token: %q", message)
		}
	})

	t.Run("expired session 401", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"unauthorized"}`)
		}))
		defer server.Close()
		parsed, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		dataDir := t.TempDir()
		writeCLISession(t, dataDir, parsed.Host, token)
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("status code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		message := strings.ToLower(stderr.String())
		if !strings.Contains(message, "session") || !strings.Contains(message, "unauthorized") {
			t.Fatalf("401 error is not clear: %q", stderr.String())
		}
		if strings.Contains(stdout.String()+stderr.String(), token) {
			t.Fatalf("401 error leaked session token: %q", stderr.String())
		}
	})

	t.Run("redirects are not followed", func(t *testing.T) {
		var targetHits atomic.Int32
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetHits.Add(1)
			_, _ = io.WriteString(w, `{"state":"redirected"}`)
		}))
		defer target.Close()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/api/status", http.StatusFound)
		}))
		defer server.Close()
		parsed, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		dataDir := t.TempDir()
		writeCLISession(t, dataDir, parsed.Host, token)
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("status code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		if targetHits.Load() != 0 {
			t.Fatalf("CLI followed redirect, target hits = %d", targetHits.Load())
		}
		if !strings.Contains(stderr.String(), "302") {
			t.Fatalf("redirect error is not clear: %q", stderr.String())
		}
		if strings.Contains(stdout.String()+stderr.String(), token) {
			t.Fatalf("redirect error leaked session token: %q", stderr.String())
		}
	})

	t.Run("API error redacts session token", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"failed with `+token+`"}`)
		}))
		defer server.Close()
		parsed, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		dataDir := t.TempDir()
		writeCLISession(t, dataDir, parsed.Host, token)
		var stdout, stderr bytes.Buffer
		code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr)
		if code == 0 || stdout.Len() != 0 {
			t.Fatalf("status code=%d stdout=%q, want non-zero and empty stdout", code, stdout.String())
		}
		if strings.Contains(stdout.String()+stderr.String(), token) {
			t.Fatalf("API error leaked session token: %q", stderr.String())
		}
		if !strings.Contains(stderr.String(), "failed with") {
			t.Fatalf("API error message was lost: %q", stderr.String())
		}
	})
}

func TestP1RunWritesControlSessionBeforeReadyAndRemovesOnNormalExit(t *testing.T) {
	dataDir := t.TempDir()
	const token = "session-lifecycle-token-789"
	proc := launchCore(t,
		"--data-dir", dataDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", token,
	)
	ready := waitReady(t, proc, 5*time.Second)
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		_ = shutdownCore(ready.Control, token)
		select {
		case <-proc.exitCh:
		case <-time.After(3 * time.Second):
		}
	})
	sessionPath := filepath.Join(dataDir, "control.session.json")
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("control session after READY = %v; stderr=%q", err, proc.stderr.String())
	}
	if strings.Contains(string(raw), token) {
		t.Fatal("control session file contains plaintext token")
	}
	vault, err := secure.OpenVault(dataDir, nil)
	if err != nil {
		t.Fatalf("open control session vault: %v", err)
	}
	session, err := readControlSession(sessionPath, vault)
	if err != nil {
		t.Fatalf("readControlSession() = %v", err)
	}
	if session.Control != ready.Control {
		t.Fatalf("session control = %q, want %q", session.Control, ready.Control)
	}
	if session.Token != token {
		t.Fatal("session token does not match running control token")
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"status", "--data-dir", dataDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("status against live core code = %d, want 0; stderr=%q", code, stderr.String())
	}
	var status map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &status); err != nil {
		t.Fatalf("status stdout is not JSON: %v: %q", err, stdout.String())
	}
	if _, ok := status["state"]; !ok {
		t.Fatalf("status payload missing state: %#v", status)
	}

	if err := shutdownCore(ready.Control, token); err != nil {
		t.Fatalf("shutdown request = %v; stderr=%q", err, proc.stderr.String())
	}
	if code := waitExit(t, proc, 5*time.Second); code != 0 {
		t.Fatalf("core exit code = %d, want 0; stderr=%q", code, proc.stderr.String())
	}
	stopped = true
	if _, err := os.Stat(sessionPath); !os.IsNotExist(err) {
		t.Fatalf("control session remained after normal exit: %v", err)
	}
	combined := proc.stderr.String() + stdout.String() + stderr.String()
	if strings.Contains(combined, token) {
		t.Fatalf("session token leaked to output: %q", combined)
	}
}
