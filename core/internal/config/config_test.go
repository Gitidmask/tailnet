package config_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

func TestDefault(t *testing.T) {
	cfg := config.Default()
	if cfg.InterfaceName != "" {
		t.Fatalf("InterfaceName = %q, want empty", cfg.InterfaceName)
	}
	if cfg.ListenAddr != "127.0.0.1:7891" {
		t.Fatalf("ListenAddr = %q, want 127.0.0.1:7891", cfg.ListenAddr)
	}
	if cfg.AcceptRoutes {
		t.Fatal("AcceptRoutes default = true, want false")
	}
	if !cfg.ExitNodeAllowLANAccess {
		t.Fatal("ExitNodeAllowLANAccess default = false, want true")
	}
	if cfg.AllowPublic || cfg.Ephemeral || cfg.ExitNode != "" || cfg.StateDir != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if err := config.Validate(cfg); err != nil {
		t.Fatalf("Validate(Default()) = %v, want nil", err)
	}
}

func TestValidateListenAddr(t *testing.T) {
	valid := []string{
		"127.0.0.1:7891",
		"localhost:7891",
		"[::1]:7891",
		"LOCALHOST:1",
		"[::1]:65535",
	}
	for _, addr := range valid {
		t.Run("valid_"+addr, func(t *testing.T) {
			if err := config.ValidateListenAddr(addr); err != nil {
				t.Fatalf("ValidateListenAddr(%q) = %v, want nil", addr, err)
			}
		})
	}

	invalid := []string{
		"",
		"127.0.0.1",
		"127.0.0.1:0",
		"127.0.0.1:65536",
		"127.0.0.1:abc",
		"127.0.0.2:7891",
		"0.0.0.0:7891",
		":7891",
		"example.com:7891",
		"::1:7891",
		"localhost:7891 ",
	}
	for _, addr := range invalid {
		t.Run("invalid_"+addr, func(t *testing.T) {
			if err := config.ValidateListenAddr(addr); err == nil {
				t.Fatalf("ValidateListenAddr(%q) = nil, want error", addr)
			}
		})
	}
}

func TestValidateControlListenAddrAllowsEphemeralPort(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
		if err := config.ValidateControlListenAddr(addr); err != nil {
			t.Fatalf("ValidateControlListenAddr(%q) = %v, want nil", addr, err)
		}
	}
	if err := config.ValidateControlListenAddr("0.0.0.0:0"); err == nil {
		t.Fatal("ValidateControlListenAddr(0.0.0.0:0) = nil, want error")
	}
}

func TestValidateExitNode(t *testing.T) {
	for _, value := range []string{
		"",
		"peer-a",
		"peer-a.tailnet.ts.net",
		"100.64.0.5",
		"fd7a:115c:a1e0::1",
		"auto:any",
		"auto:preferred",
	} {
		if err := config.ValidateExitNode(value); err != nil {
			t.Fatalf("ValidateExitNode(%q) = %v, want nil", value, err)
		}
	}
	for _, value := range []string{
		" ",
		"auto:",
		"bad peer",
		"http://peer",
		"peer:22",
		"peer/route",
		strings.Repeat("a", 254),
	} {
		if err := config.ValidateExitNode(value); err == nil {
			t.Fatalf("ValidateExitNode(%q) = nil, want error", value)
		}
	}
}

func TestValidateCollectsAllFieldErrors(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "   "
	cfg.ListenAddr = "0.0.0.0:7891"
	cfg.ControlURL = "ftp://control.example"
	cfg.ExitNode = "bad peer"
	cfg.AuthKey = "tskey-super-secret"

	err := config.Validate(cfg)
	if err == nil {
		t.Fatal("Validate() = nil, want errors")
	}
	var validationErr *config.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("Validate() error type = %T, want *config.ValidationError", err)
	}
	if len(validationErr.Errors) < 4 {
		t.Fatalf("collected %d field errors, want at least 4: %v", len(validationErr.Errors), validationErr.Errors)
	}
	fields := map[string]bool{}
	for _, fieldErr := range validationErr.Errors {
		fields[fieldErr.Field] = true
	}
	for _, want := range []string{"interfaceName", "listenAddr", "controlUrl", "exitNode"} {
		if !fields[want] {
			t.Errorf("missing validation error for %s in %v", want, validationErr.Errors)
		}
	}
	if strings.Contains(err.Error(), cfg.AuthKey) {
		t.Fatalf("validation error leaked authKey: %q", err.Error())
	}
}

func TestValidateControlURL(t *testing.T) {
	cfg := config.Default()
	for _, value := range []string{
		"",
		"https://controlplane.tailscale.com",
		"http://127.0.0.1:8080",
		"https://control.example/base?x=1",
	} {
		cfg.ControlURL = value
		if err := config.Validate(cfg); err != nil {
			t.Fatalf("ControlURL %q rejected: %v", value, err)
		}
	}
	for _, value := range []string{
		"controlplane.tailscale.com",
		"ftp://control.example",
		"https://",
		"http:///path",
		"://bad",
	} {
		cfg.ControlURL = value
		if err := config.Validate(cfg); err == nil {
			t.Fatalf("ControlURL %q accepted, want error", value)
		}
	}
}

func TestLoadMissingReturnsDefaultsAndLoadFillsDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(missing) = %v", err)
	}
	if !reflect.DeepEqual(cfg, config.Default()) {
		t.Fatalf("Load(missing) = %+v, want defaults", cfg)
	}

	if err := os.WriteFile(path, []byte(`{"interfaceName":"Ethernet","allowPublic":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path)
	if err != nil {
		t.Fatalf("Load(partial) = %v", err)
	}
	if cfg.InterfaceName != "Ethernet" || !cfg.AllowPublic {
		t.Fatalf("Load(partial) = %+v", cfg)
	}
	if cfg.ListenAddr != "127.0.0.1:7891" || !cfg.ExitNodeAllowLANAccess {
		t.Fatalf("Load(partial) lost defaults: %+v", cfg)
	}
}

func TestLoadMalformedReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"listenAddr":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil {
		t.Fatal("Load(malformed) = nil, want error")
	}
}

func TestSaveAtomicOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")
	first := config.Default()
	first.InterfaceName = "Ethernet"
	first.AuthKey = "tskey-secret"
	if err := config.Save(path, first); err != nil {
		t.Fatalf("Save(first) = %v", err)
	}

	second := first
	second.InterfaceName = "WLAN"
	second.AllowPublic = true
	if err := config.Save(path, second); err != nil {
		t.Fatalf("Save(second) = %v", err)
	}

	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(after save) = %v", err)
	}
	if !reflect.DeepEqual(got, second) {
		t.Fatalf("Load(after save) = %+v, want %+v", got, second)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !reflect.DeepEqual(names, []string{"config.json", "vault.key"}) {
		t.Fatalf("directory entries = %v, want config.json and vault.key", names)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("saved file is not JSON: %v", err)
	}
	if decoded["format"] != "tailnet-sealed-v1" {
		t.Fatalf("saved file format = %v, want encrypted envelope", decoded["format"])
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Fatal("saved config does not end with newline")
	}
}

func TestSaveFailedWriteKeepsExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := config.Default()
	original.InterfaceName = "Ethernet"
	if err := config.Save(path, original); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	badParent := filepath.Join(dir, "blocked")
	if err := os.WriteFile(badParent, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(filepath.Join(badParent, "config.json"), original); err == nil {
		t.Fatal("Save under regular file parent = nil, want error")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("failed save modified the previous config file")
	}
}

func TestPatchUnmarshalAndApply(t *testing.T) {
	var patch config.Patch
	if err := json.Unmarshal([]byte(`{"allowPublic":true,"exitNode":"peer-a"}`), &patch); err != nil {
		t.Fatalf("Unmarshal(valid patch) = %v", err)
	}
	if patch.AllowPublic == nil || !*patch.AllowPublic {
		t.Fatalf("AllowPublic = %v, want true", patch.AllowPublic)
	}
	if patch.ExitNode == nil || *patch.ExitNode != "peer-a" {
		t.Fatalf("ExitNode = %v, want peer-a", patch.ExitNode)
	}
	base := config.Default()
	base.InterfaceName = "Ethernet"
	got := config.ApplyPatch(base, patch)
	if !got.AllowPublic || got.ExitNode != "peer-a" || got.InterfaceName != "Ethernet" {
		t.Fatalf("ApplyPatch = %+v", got)
	}
	if got.ListenAddr != base.ListenAddr || got.ExitNodeAllowLANAccess != base.ExitNodeAllowLANAccess {
		t.Fatalf("ApplyPatch changed absent fields: %+v", got)
	}

	for _, raw := range []string{
		`null`,
		`[]`,
		`{"unknownField":true}`,
		`{"allowPublic":null}`,
		`{"allowPublic":"yes"}`,
		`{"listenAddr":123}`,
	} {
		var invalid config.Patch
		if err := json.Unmarshal([]byte(raw), &invalid); err == nil {
			t.Errorf("Unmarshal(%s) = nil, want error", raw)
		}
	}
}

func TestConfigChangeCategories(t *testing.T) {
	base := config.Default()
	changed := base
	changed.AllowPublic = true
	if !config.AllowPublicChanged(base, changed) {
		t.Fatal("AllowPublicChanged = false, want true")
	}
	if config.ListenChanged(base, changed) || config.RuntimeChanged(base, changed) {
		t.Fatal("allowPublic change classified as listen/runtime change")
	}

	changed = base
	changed.ListenAddr = "127.0.0.1:9999"
	if !config.ListenChanged(base, changed) {
		t.Fatal("ListenChanged = false, want true")
	}
	if config.RuntimeChanged(base, changed) {
		t.Fatal("listen change classified as runtime change")
	}

	for _, mutate := range []func(*config.Config){
		func(c *config.Config) { c.InterfaceName = "WLAN" },
		func(c *config.Config) { c.Hostname = "host" },
		func(c *config.Config) { c.AuthKey = "key" },
		func(c *config.Config) { c.ControlURL = "https://control.example" },
		func(c *config.Config) { c.StateDir = "custom" },
		func(c *config.Config) { c.AcceptRoutes = true },
		func(c *config.Config) { c.ExitNode = "peer" },
		func(c *config.Config) { c.ExitNodeAllowLANAccess = false },
		func(c *config.Config) { c.Ephemeral = true },
	} {
		changed = base
		mutate(&changed)
		if !config.RuntimeChanged(base, changed) {
			t.Fatalf("RuntimeChanged = false for %+v", changed)
		}
	}
}

func TestStorePersistsAndClearsAuthKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "config.json")
	cfg := config.Default()
	cfg.AuthKey = "tskey-secret"
	store := config.NewStore(path, cfg)
	if store.Path() != path {
		t.Fatalf("Store.Path() = %q, want %q", store.Path(), path)
	}
	if got := store.Current(); !reflect.DeepEqual(got, cfg) {
		t.Fatalf("Store.Current() = %+v, want %+v", got, cfg)
	}

	next := cfg
	next.InterfaceName = "WLAN"
	if err := store.Save(next); err != nil {
		t.Fatalf("Store.Save() = %v", err)
	}
	onDisk, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(onDisk, next) {
		t.Fatalf("disk config = %+v, want %+v", onDisk, next)
	}

	if err := store.ClearAuthKey(); err != nil {
		t.Fatalf("Store.ClearAuthKey() = %v", err)
	}
	if store.Current().AuthKey != "" {
		t.Fatalf("in-memory authKey = %q, want empty", store.Current().AuthKey)
	}
	onDisk, err = config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.AuthKey != "" {
		t.Fatalf("disk authKey = %q, want empty", onDisk.AuthKey)
	}
}

func TestResolvePaths(t *testing.T) {
	explicit := filepath.Join(t.TempDir(), "explicit")
	t.Setenv("TAILNET_DATA_DIR", filepath.Join(t.TempDir(), "from-env"))

	got, err := config.ResolveDataDir(explicit)
	if err != nil {
		t.Fatal(err)
	}
	if got != explicit {
		t.Fatalf("ResolveDataDir(explicit) = %q, want %q", got, explicit)
	}

	got, err = config.ResolveDataDir("")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean(os.Getenv("TAILNET_DATA_DIR")) {
		t.Fatalf("ResolveDataDir(env) = %q, want env value", got)
	}

	t.Setenv("TAILNET_DATA_DIR", "")
	got, err = config.ResolveDataDir("")
	if err != nil {
		t.Fatal(err)
	}
	userConfigDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(userConfigDir, "tailnet")
	if got != want {
		t.Fatalf("ResolveDataDir(default) = %q, want %q", got, want)
	}

	dataDir := filepath.Join(t.TempDir(), "data")
	cfg := config.Default()
	if got := config.StateDir(cfg, dataDir); got != filepath.Join(dataDir, "state") {
		t.Fatalf("StateDir(default) = %q", got)
	}
	absState := filepath.Join(t.TempDir(), "custom-state")
	cfg.StateDir = absState
	if got := config.StateDir(cfg, dataDir); got != absState {
		t.Fatalf("StateDir(abs) = %q, want %q", got, absState)
	}
	cfg.StateDir = "relative-state"
	if got := config.StateDir(cfg, dataDir); got != filepath.Join(dataDir, "relative-state") {
		t.Fatalf("StateDir(relative) = %q", got)
	}
}
