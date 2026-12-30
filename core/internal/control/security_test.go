package control

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

func TestSettingsResponsesRedactSecrets(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "WLAN"
	cfg.AuthKey = "tskey-control-secret"
	cfg.ProxyAuth = config.ProxyAuth{Username: "alice", Password: "proxy-control-secret"}
	status := sampleStatus()
	status.Config = cfg
	service := &fakeService{
		status:             status,
		settingsConfig:     cfg,
		settingsDataDir:    `D:\data`,
		settingsConfigPath: `D:\data\config.json`,
	}
	handler := NewHandler(service, newFakeAdmin(), testControlToken, testControlPort, log.New(io.Discard, "", 0))

	for _, path := range []string{"/api/settings", "/api/status"} {
		rec := serveRequest(handler, validRequest(http.MethodGet, path, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), cfg.AuthKey) ||
			strings.Contains(rec.Body.String(), cfg.ProxyAuth.Password) {
			t.Fatalf("GET %s leaked secret: %s", path, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		secrets, _ := payload["secrets"].(map[string]any)
		if secrets["authKeySet"] != true || secrets["proxyPasswordSet"] != true {
			t.Fatalf("GET %s secrets = %v, want both true", path, secrets)
		}
		rawConfig, _ := payload["config"].(map[string]any)
		if rawConfig["authKey"] != "" {
			t.Fatalf("GET %s authKey = %v, want empty", path, rawConfig["authKey"])
		}
		proxyAuth, _ := rawConfig["proxyAuth"].(map[string]any)
		if proxyAuth["password"] != "" {
			t.Fatalf("GET %s proxy password = %v, want empty", path, proxyAuth["password"])
		}
	}
}

func TestSensitiveControlMutationsRequireAdmin(t *testing.T) {
	service := &fakeService{status: sampleStatus()}
	handler := NewHandler(service, newFakeAdmin(), testControlToken, testControlPort, log.New(io.Discard, "", 0))

	tests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/api/settings", `{"interfaceName":"Ethernet"}`},
		{http.MethodPost, "/api/exit-node", `{"exitNode":"peer-a"}`},
	}
	for _, test := range tests {
		req := validRequest(test.method, test.path, test.body)
		req.Header.Del(AdminTokenHeader)
		rec := serveRequest(handler, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s without admin = %d, want 403; body=%s", test.method, test.path, rec.Code, rec.Body.String())
		}
	}
	if len(service.updateCalls) != 0 || len(service.exitNodeCalls) != 0 {
		t.Fatalf("sensitive mutation reached service: updates=%v exit=%v", service.updateCalls, service.exitNodeCalls)
	}
}

func TestAdminEndpointsIssueTokensAndReset(t *testing.T) {
	service := &fakeService{status: sampleStatus()}
	admin := newFakeAdmin()
	handler := NewHandler(service, admin, testControlToken, testControlPort, log.New(io.Discard, "", 0))

	rec := serveRequest(handler, validRequest(http.MethodGet, "/api/security", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/security = %d: %s", rec.Code, rec.Body.String())
	}
	if body := decodeBody(t, rec); body["passwordConfigured"] != false {
		t.Fatalf("passwordConfigured = %v, want false", body["passwordConfigured"])
	}

	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/setup", `{"password":"short"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("weak setup = %d: %s", rec.Code, rec.Body.String())
	}
	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/setup", `{"password":"correct-password"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup = %d: %s", rec.Code, rec.Body.String())
	}
	setupToken, _ := decodeBody(t, rec)["token"].(string)
	expiresText, _ := decodeBody(t, rec)["expiresAt"].(string)
	if setupToken == "" || expiresText == "" {
		t.Fatalf("setup response = %s", rec.Body.String())
	}
	if _, err := time.Parse(time.RFC3339, expiresText); err != nil {
		t.Fatalf("expiresAt = %q: %v", expiresText, err)
	}
	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/setup", `{"password":"correct-password"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("second setup = %d: %s", rec.Code, rec.Body.String())
	}
	req := validRequest(http.MethodPut, "/api/settings", `{"interfaceName":"Ethernet"}`)
	req.Header.Set(AdminTokenHeader, setupToken)
	if rec = serveRequest(handler, req); rec.Code != http.StatusOK {
		t.Fatalf("PUT with setup token = %d: %s", rec.Code, rec.Body.String())
	}

	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/unlock", `{"password":"wrong-password"}`))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong unlock = %d: %s", rec.Code, rec.Body.String())
	}
	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/unlock", `{"password":"correct-password"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("unlock = %d: %s", rec.Code, rec.Body.String())
	}
	unlockToken, _ := decodeBody(t, rec)["token"].(string)
	if unlockToken == "" {
		t.Fatalf("unlock response missing token: %s", rec.Body.String())
	}

	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/reset", `{"confirm":"reset"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reset wrong confirmation = %d: %s", rec.Code, rec.Body.String())
	}
	rec = serveRequest(handler, validRequest(http.MethodPost, "/api/admin/reset", `{"confirm":"RESET"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("reset = %d: %s", rec.Code, rec.Body.String())
	}
	admin.mu.Lock()
	resetCalls := admin.resetCalls
	admin.mu.Unlock()
	if resetCalls != 1 {
		t.Fatalf("reset calls = %d, want 1", resetCalls)
	}
	req = validRequest(http.MethodPut, "/api/settings", `{"interfaceName":"Ethernet"}`)
	req.Header.Set(AdminTokenHeader, unlockToken)
	if rec = serveRequest(handler, req); rec.Code != http.StatusForbidden {
		t.Fatalf("PUT after reset = %d, want 403: %s", rec.Code, rec.Body.String())
	}
}
