package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
)

func decodeHealth(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("health response is not JSON: %v: %q", err, body)
	}
	return decoded
}

func TestP1HealthReturnsFullContract(t *testing.T) {
	status := sampleStatus()
	if err := json.Unmarshal([]byte(`{
		"forwards":[
			{"listen":"127.0.0.1:5432","target":"db.tailnet:5432","listening":true,"error":""},
			{"listen":"127.0.0.1:5433","target":"db2.tailnet:5432","listening":false,"error":"bind failed"}
		],
		"proxy":{"protocols":["http","socks5"]}
	}`), status); err != nil {
		t.Fatalf("configure sample status: %v", err)
	}
	service := &fakeService{status: status}
	handler := newFakeHandler(service)

	rec := serveRequest(handler, validRequest(http.MethodGet, "/api/health", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%q", rec.Code, rec.Body.String())
	}
	health := decodeHealth(t, rec.Body.Bytes())
	if health["ok"] != true {
		t.Fatalf("health.ok = %#v, want true: %v", health["ok"], health)
	}
	if health["version"] != config.Version {
		t.Fatalf("health.version = %#v, want %q", health["version"], config.Version)
	}
	if health["state"] != runtime.StateRunning || health["online"] != true ||
		health["interfaceAvailable"] != true || health["proxyListening"] != true ||
		health["error"] != "" {
		t.Fatalf("health status fields = %#v", health)
	}
	if got, ok := health["protocols"].([]any); !ok || !reflect.DeepEqual(got, []any{"http", "socks5"}) {
		t.Fatalf("health.protocols = %#v, want [http socks5]", health["protocols"])
	}
	if health["forwardsListening"] != float64(1) || health["forwardsTotal"] != float64(2) {
		t.Fatalf("health forwards counts = listening:%#v total:%#v, want 1/2",
			health["forwardsListening"], health["forwardsTotal"])
	}
	memory, ok := health["memory"].(map[string]any)
	if !ok {
		t.Fatalf("health.memory = %#v, want object", health["memory"])
	}
	for _, field := range []string{"allocBytes", "heapAllocBytes", "sysBytes", "numGC", "limitBytes"} {
		value, exists := memory[field]
		if !exists {
			t.Fatalf("health.memory missing %s: %#v", field, memory)
		}
		if _, ok := value.(float64); !ok {
			t.Fatalf("health.memory.%s = %#v, want number", field, value)
		}
	}
	if limit, _ := memory["limitBytes"].(float64); limit <= 0 {
		t.Fatalf("health.memory.limitBytes = %v, want positive", limit)
	}
}

func TestP1HealthOKRulesAndStatusFailure(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*runtime.Status)
		statusErr  error
		wantOK     bool
		wantState  string
		wantErrSub string
	}{
		{
			name: "failed state",
			mutate: func(status *runtime.Status) {
				status.State = runtime.StateFailed
			},
			wantState: runtime.StateFailed,
		},
		{
			name: "non empty error",
			mutate: func(status *runtime.Status) {
				status.Error = "interface unavailable"
			},
			wantState:  runtime.StateRunning,
			wantErrSub: "interface unavailable",
		},
		{
			name:       "status query error",
			statusErr:  errors.New("status backend unavailable"),
			wantState:  "unknown",
			wantErrSub: "status backend unavailable",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status := sampleStatus()
			if test.mutate != nil {
				test.mutate(status)
			}
			service := &fakeService{status: status, statusErr: test.statusErr}
			rec := serveRequest(newFakeHandler(service), validRequest(http.MethodGet, "/api/health", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("health status = %d, want 200 even on failure; body=%q", rec.Code, rec.Body.String())
			}
			health := decodeHealth(t, rec.Body.Bytes())
			if health["ok"] != test.wantOK {
				t.Fatalf("health.ok = %#v, want %v: %v", health["ok"], test.wantOK, health)
			}
			if health["state"] != test.wantState {
				t.Fatalf("health.state = %#v, want %q", health["state"], test.wantState)
			}
			if test.wantErrSub != "" {
				message, _ := health["error"].(string)
				if !strings.Contains(message, test.wantErrSub) {
					t.Fatalf("health.error = %q, want substring %q", message, test.wantErrSub)
				}
			}
			if protocols, ok := health["protocols"].([]any); !ok || len(protocols) == 0 {
				t.Fatalf("health.protocols = %#v, want non-empty array", health["protocols"])
			}
			if _, ok := health["memory"].(map[string]any); !ok {
				t.Fatalf("health.memory = %#v, want object", health["memory"])
			}
		})
	}
}

func TestP1HealthMergesProxyAndInterfaceErrorsAndRedactsSecrets(t *testing.T) {
	const authKey = "tskey-health-secret-123"
	const proxyPassword = "health-proxy-password-456"
	tests := []struct {
		name         string
		runtimeErr   string
		proxyErr     string
		interfaceErr string
		wantError    string
	}{
		{
			name:      "proxy error only",
			proxyErr:  "proxy listener failed",
			wantError: "proxy listener failed",
		},
		{
			name:         "interface error only",
			interfaceErr: "interface Ethernet unavailable",
			wantError:    "interface Ethernet unavailable",
		},
		{
			name:         "all errors joined",
			runtimeErr:   "runtime bind failed",
			proxyErr:     "proxy listener failed",
			interfaceErr: "interface Ethernet unavailable",
			wantError:    "runtime bind failed; proxy listener failed; interface Ethernet unavailable",
		},
		{
			name:         "credentials redacted",
			runtimeErr:   "auth rejected " + authKey,
			proxyErr:     "proxy rejected " + proxyPassword,
			interfaceErr: "interface offline",
			wantError:    "auth rejected [redacted]; proxy rejected [redacted]; interface offline",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status := sampleStatus()
			status.State = runtime.StateRunning
			status.Error = test.runtimeErr
			status.Proxy.Error = test.proxyErr
			status.Interface.Error = test.interfaceErr
			status.Config.AuthKey = authKey
			status.Config.ProxyAuth = config.ProxyAuth{
				Username: "alice",
				Password: proxyPassword,
			}
			service := &fakeService{
				status:         status,
				settingsConfig: status.Config,
			}
			rec := serveRequest(newFakeHandler(service), validRequest(http.MethodGet, "/api/health", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("health status = %d, want 200; body=%q", rec.Code, rec.Body.String())
			}
			health := decodeHealth(t, rec.Body.Bytes())
			if health["ok"] != false {
				t.Fatalf("health.ok = %#v, want false when an error is present: %v", health["ok"], health)
			}
			if health["error"] != test.wantError {
				t.Fatalf("health.error = %#v, want %q", health["error"], test.wantError)
			}
			for _, secret := range []string{authKey, proxyPassword} {
				if strings.Contains(rec.Body.String(), secret) {
					t.Fatalf("health response leaked credential %q: %q", secret, rec.Body.String())
				}
			}
		})
	}
}
