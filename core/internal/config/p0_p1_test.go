package config_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

func decodeConfigJSON(t *testing.T, raw string) config.Config {
	t.Helper()
	cfg := config.Default()
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal(%s) = %v", raw, err)
	}
	return cfg
}

func marshalJSONMap(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() = %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(%s) = %v", raw, err)
	}
	return decoded
}

func TestP1ConfigDefaultsAndSerializedShape(t *testing.T) {
	obj := marshalJSONMap(t, config.Default())

	forwards, ok := obj["forwards"]
	if !ok {
		t.Fatal("default config JSON is missing forwards")
	}
	forwardList, ok := forwards.([]any)
	if !ok || len(forwardList) != 0 {
		t.Fatalf("default forwards = %#v, want []", forwards)
	}

	proxyAuth, ok := obj["proxyAuth"].(map[string]any)
	if !ok {
		t.Fatalf("default proxyAuth = %#v, want object", obj["proxyAuth"])
	}
	for _, field := range []string{"username", "password", "passwordFile"} {
		value, exists := proxyAuth[field]
		if !exists || value != "" {
			t.Fatalf("default proxyAuth.%s = %#v (exists=%v), want empty string", field, value, exists)
		}
	}
}

func TestP1ValidateForwardsRules(t *testing.T) {
	tooMany := make([]string, 0, 65)
	for i := 0; i < 65; i++ {
		tooMany = append(tooMany, fmt.Sprintf(`{"listen":"127.0.0.1:%d","target":"peer.tailnet:5432"}`, 10000+i))
	}
	exactlyMax := tooMany[:64]

	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{
			name: "valid",
			raw:  `{"forwards":[{"listen":"127.0.0.1:5432","target":"db.tailnet:5432"}]}`,
		},
		{
			name: "valid localhost and IPv6",
			raw:  `{"listenAddr":"localhost:7891","forwards":[{"listen":"localhost:5432","target":"db.tailnet:5432"},{"listen":"[::1]:5433","target":"[fd7a:115c:a1e0::2]:5432"}]}`,
		},
		{
			name: "exactly 64",
			raw:  `{"forwards":[` + strings.Join(exactlyMax, ",") + `]}`,
		},
		{
			name:    "more than 64",
			raw:     `{"forwards":[` + strings.Join(tooMany, ",") + `]}`,
			wantErr: true,
		},
		{
			name:    "non loopback listen",
			raw:     `{"forwards":[{"listen":"0.0.0.0:5432","target":"db.tailnet:5432"}]}`,
			wantErr: true,
		},
		{
			name:    "listen without port",
			raw:     `{"forwards":[{"listen":"127.0.0.1","target":"db.tailnet:5432"}]}`,
			wantErr: true,
		},
		{
			name:    "listen port zero",
			raw:     `{"forwards":[{"listen":"127.0.0.1:0","target":"db.tailnet:5432"}]}`,
			wantErr: true,
		},
		{
			name:    "duplicate normalized listen",
			raw:     `{"forwards":[{"listen":"localhost:5432","target":"a.tailnet:1"},{"listen":"127.0.0.1:5432","target":"b.tailnet:2"}]}`,
			wantErr: true,
		},
		{
			name:    "conflict with normalized listenAddr",
			raw:     `{"listenAddr":"localhost:7891","forwards":[{"listen":"127.0.0.1:7891","target":"db.tailnet:5432"}]}`,
			wantErr: true,
		},
		{
			name:    "target with scheme",
			raw:     `{"forwards":[{"listen":"127.0.0.1:5432","target":"http://db.tailnet:5432"}]}`,
			wantErr: true,
		},
		{
			name:    "target without port",
			raw:     `{"forwards":[{"listen":"127.0.0.1:5432","target":"db.tailnet"}]}`,
			wantErr: true,
		},
		{
			name:    "target with userinfo",
			raw:     `{"forwards":[{"listen":"127.0.0.1:5432","target":"user@db.tailnet:5432"}]}`,
			wantErr: true,
		},
		{
			name:    "target with path",
			raw:     `{"forwards":[{"listen":"127.0.0.1:5432","target":"db.tailnet:5432/path"}]}`,
			wantErr: true,
		},
		{
			name:    "target with port zero",
			raw:     `{"forwards":[{"listen":"127.0.0.1:5432","target":"db.tailnet:0"}]}`,
			wantErr: true,
		},
		{
			name:    "target with whitespace",
			raw:     `{"forwards":[{"listen":"127.0.0.1:5432","target":"db.tailnet :5432"}]}`,
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := config.Validate(decodeConfigJSON(t, test.raw))
			if test.wantErr && err == nil {
				t.Fatal("Validate() = nil, want error")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestP1ValidateProxyAuthRules(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "disabled", raw: `{}`},
		{name: "password", raw: `{"proxyAuth":{"username":"alice","password":"secret"}}`},
		{name: "password file", raw: `{"proxyAuth":{"username":"alice","passwordFile":"auth.txt"}}`},
		{name: "missing password", raw: `{"proxyAuth":{"username":"alice"}}`, wantErr: true},
		{name: "missing username", raw: `{"proxyAuth":{"password":"secret"}}`, wantErr: true},
		{name: "both password sources", raw: `{"proxyAuth":{"username":"alice","password":"a","passwordFile":"b"}}`, wantErr: true},
		{name: "blank username", raw: `{"proxyAuth":{"username":"   ","password":"secret"}}`, wantErr: true},
		{
			name:    "username over 255 bytes",
			raw:     `{"proxyAuth":{"username":"` + strings.Repeat("a", 256) + `","password":"secret"}}`,
			wantErr: true,
		},
		{
			name:    "password over 255 bytes",
			raw:     `{"proxyAuth":{"username":"alice","password":"` + strings.Repeat("p", 256) + `"}}`,
			wantErr: true,
		},
		{
			name: "username and password at limit",
			raw: `{"proxyAuth":{"username":"` + strings.Repeat("u", 255) + `","password":"` +
				strings.Repeat("p", 255) + `"}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := config.Validate(decodeConfigJSON(t, test.raw))
			if test.wantErr && err == nil {
				t.Fatal("Validate() = nil, want error")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestP1PatchForwardsAndProxyAuthReplaceWholeValues(t *testing.T) {
	base := decodeConfigJSON(t, `{
		"interfaceName":"Ethernet",
		"forwards":[{"listen":"127.0.0.1:5432","target":"old.tailnet:5432"}],
		"proxyAuth":{"username":"old","passwordFile":"old-password.txt"}
	}`)
	var patch config.Patch
	if err := json.Unmarshal([]byte(`{
		"forwards":[{"listen":"127.0.0.1:5555","target":"new.tailnet:5555"}],
		"proxyAuth":{"username":"new","password":"new-secret"}
	}`), &patch); err != nil {
		t.Fatalf("Unmarshal(patch) = %v", err)
	}
	next := config.ApplyPatch(base, patch)
	obj := marshalJSONMap(t, next)

	forwards, ok := obj["forwards"].([]any)
	if !ok || len(forwards) != 1 {
		t.Fatalf("patched forwards = %#v, want one rule", obj["forwards"])
	}
	rule, ok := forwards[0].(map[string]any)
	if !ok || rule["listen"] != "127.0.0.1:5555" || rule["target"] != "new.tailnet:5555" {
		t.Fatalf("patched forward = %#v", forwards[0])
	}
	auth, ok := obj["proxyAuth"].(map[string]any)
	if !ok || auth["username"] != "new" || auth["password"] != "new-secret" || auth["passwordFile"] != "" {
		t.Fatalf("patched proxyAuth = %#v, want full replacement", obj["proxyAuth"])
	}

	var clear config.Patch
	if err := json.Unmarshal([]byte(`{"forwards":[],"proxyAuth":{}}`), &clear); err != nil {
		t.Fatalf("Unmarshal(clear patch) = %v", err)
	}
	cleared := marshalJSONMap(t, config.ApplyPatch(next, clear))
	if forwards, ok := cleared["forwards"].([]any); !ok || len(forwards) != 0 {
		t.Fatalf("cleared forwards = %#v, want []", cleared["forwards"])
	}
	clearedAuth, ok := cleared["proxyAuth"].(map[string]any)
	if !ok || clearedAuth["username"] != "" || clearedAuth["password"] != "" || clearedAuth["passwordFile"] != "" {
		t.Fatalf("cleared proxyAuth = %#v, want empty object fields", cleared["proxyAuth"])
	}
}

func TestP1SaveWritesDefaultNewFields(t *testing.T) {
	path := t.TempDir() + "/config.json"
	if err := config.Save(path, config.Default()); err != nil {
		t.Fatalf("Save() = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	obj := marshalJSONMap(t, json.RawMessage(raw))
	if array, ok := obj["forwards"].([]any); !ok || len(array) != 0 {
		t.Fatalf("saved forwards = %#v, want []", obj["forwards"])
	}
	if _, ok := obj["proxyAuth"].(map[string]any); !ok {
		t.Fatalf("saved proxyAuth = %#v, want object", obj["proxyAuth"])
	}
}

func TestP1ResolveProxyAuth(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("file-secret\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	credentials, err := config.ResolveProxyAuth(config.ProxyAuth{
		Username:     "alice",
		PasswordFile: "secret.txt",
	}, dir)
	if err != nil {
		t.Fatalf("ResolveProxyAuth(relative file) = %v", err)
	}
	if !credentials.Enabled || credentials.Username != "alice" || credentials.Password != "file-secret" {
		t.Fatalf("credentials = %+v", credentials)
	}

	credentials, err = config.ResolveProxyAuth(config.ProxyAuth{
		Username: "alice",
		Password: "direct-password",
	}, dir)
	if err != nil || credentials.Password != "direct-password" {
		t.Fatalf("ResolveProxyAuth(direct) = %+v, %v", credentials, err)
	}

	credentials, err = config.ResolveProxyAuth(config.ProxyAuth{}, dir)
	if err != nil || credentials.Enabled {
		t.Fatalf("ResolveProxyAuth(disabled) = %+v, %v", credentials, err)
	}

	trailingCases := []struct {
		content string
		want    string
	}{
		{content: "line\n", want: "line"},
		{content: "crlf\r\n", want: "crlf"},
		{content: "two\n\n", want: "two\n"},
		{content: "two\r\n\r\n", want: "two\r\n"},
	}
	for i, test := range trailingCases {
		name := fmt.Sprintf("trailing-%d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(test.content), 0o600); err != nil {
			t.Fatal(err)
		}
		credentials, err := config.ResolveProxyAuth(config.ProxyAuth{
			Username:     "alice",
			PasswordFile: name,
		}, dir)
		if err != nil || credentials.Password != test.want {
			t.Fatalf("trailing case %q: credentials=%+v err=%v, want %q", test.content, credentials, err, test.want)
		}
	}

	errorCases := []struct {
		name        string
		content     []byte
		missing     bool
		wantContain string
	}{
		{name: "empty", content: []byte(""), wantContain: "empty"},
		{name: "only newline", content: []byte("\n"), wantContain: "empty"},
		{name: "unreadable", missing: true, wantContain: "read"},
		{name: "oversized file", content: []byte(strings.Repeat("x", config.MaxPasswordFileBytes+1)), wantContain: "4096"},
		{name: "resolved password too long", content: []byte(strings.Repeat("x", config.MaxProxyAuthBytes+1)), wantContain: "255"},
	}
	for _, test := range errorCases {
		t.Run(test.name, func(t *testing.T) {
			name := test.name + ".txt"
			if !test.missing {
				if err := os.WriteFile(filepath.Join(dir, name), test.content, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := config.ResolveProxyAuth(config.ProxyAuth{
				Username:     "alice",
				PasswordFile: name,
			}, dir)
			if err == nil {
				t.Fatal("ResolveProxyAuth() = nil, want error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(test.wantContain)) {
				t.Fatalf("ResolveProxyAuth() error = %q, want substring %q", err, test.wantContain)
			}
		})
	}
}

func TestP1NewFieldsDoNotClassifyAsRuntimeChange(t *testing.T) {
	base := config.Default()
	forwardsChanged := decodeConfigJSON(t, `{"forwards":[{"listen":"127.0.0.1:5432","target":"db.tailnet:5432"}]}`)
	if !config.ForwardsChanged(base, forwardsChanged) {
		t.Fatal("ForwardsChanged = false, want true")
	}
	if config.RuntimeChanged(base, forwardsChanged) || config.ListenChanged(base, forwardsChanged) {
		t.Fatal("forwards change classified as runtime/listen change")
	}
	authChanged := decodeConfigJSON(t, `{"proxyAuth":{"username":"alice","password":"secret"}}`)
	if !config.ProxyAuthChanged(base, authChanged) {
		t.Fatal("ProxyAuthChanged = false, want true")
	}
	if config.RuntimeChanged(base, authChanged) || config.ListenChanged(base, authChanged) {
		t.Fatal("proxyAuth change classified as runtime/listen change")
	}
}

func TestP1ValidateDoesNotReadPasswordFile(t *testing.T) {
	cfg := decodeConfigJSON(t, `{"proxyAuth":{"username":"alice","passwordFile":"missing-password.txt"}}`)
	if err := config.Validate(cfg); err != nil {
		t.Fatalf("Validate() = %v, want nil (file is checked fail-closed at apply time)", err)
	}
}
