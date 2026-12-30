package config_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

func TestSaveEncryptsConfigAndRejectsTampering(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := config.Default()
	cfg.InterfaceName = "WLAN"
	cfg.AuthKey = "tskey-super-secret"
	cfg.ProxyAuth = config.ProxyAuth{Username: "alice", Password: "proxy-secret"}
	if err := config.Save(path, cfg); err != nil {
		t.Fatalf("Save() = %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, plaintext := range []string{"tskey-super-secret", "proxy-secret", `"interfaceName"`} {
		if bytes.Contains(raw, []byte(plaintext)) {
			t.Fatalf("saved config contains plaintext %q: %s", plaintext, raw)
		}
	}
	envelope := decodeEnvelope(t, raw)
	if envelope["format"] != "tailnet-sealed-v1" {
		t.Fatalf("format = %v, want tailnet-sealed-v1", envelope["format"])
	}
	ciphertext, _ := envelope["ciphertext"].(string)
	if ciphertext == "" {
		t.Fatal("encrypted config has no ciphertext")
	}
	tamperedCiphertext := []byte(ciphertext)
	if tamperedCiphertext[0] == 'A' {
		tamperedCiphertext[0] = 'B'
	} else {
		tamperedCiphertext[0] = 'A'
	}
	tampered := bytes.Replace(raw, []byte(ciphertext), tamperedCiphertext, 1)
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil {
		t.Fatal("Load(tampered) = nil, want authentication error")
	}
}

func TestLoadMigratesLegacyPlaintextConfigWithEncryptedBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := []byte(`{"interfaceName":"WLAN","authKey":"tskey-legacy-secret","listenAddr":"127.0.0.1:7891"}`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load(legacy) = %v", err)
	}
	if cfg.InterfaceName != "WLAN" || cfg.AuthKey != "tskey-legacy-secret" {
		t.Fatalf("Load(legacy) = %+v", cfg)
	}
	migrated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(migrated, []byte("tskey-legacy-secret")) {
		t.Fatalf("migrated config still contains plaintext: %s", migrated)
	}
	if got := decodeEnvelope(t, migrated)["format"]; got != "tailnet-sealed-v1" {
		t.Fatalf("migrated format = %v, want tailnet-sealed-v1", got)
	}

	backup, err := os.ReadFile(path + ".v1.bak")
	if err != nil {
		t.Fatalf("encrypted legacy backup missing: %v", err)
	}
	if bytes.Contains(backup, []byte("tskey-legacy-secret")) {
		t.Fatalf("backup contains plaintext secret: %s", backup)
	}
	if got := decodeEnvelope(t, backup)["format"]; got != "tailnet-sealed-v1" {
		t.Fatalf("backup format = %v, want tailnet-sealed-v1", got)
	}
	reloaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("second Load() = %v", err)
	}
	if reloaded.InterfaceName != "WLAN" || reloaded.AuthKey != "tskey-legacy-secret" {
		t.Fatalf("second Load() = %+v", reloaded)
	}
}

func TestLoadRejectsPlaintextConfigAfterVaultCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	cfg.InterfaceName = "WLAN"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"interfaceName":"Ethernet","allowPublic":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil {
		t.Fatal("Load(plaintext after vault creation) = nil, want error")
	}
}

func TestLoadRejectsEncryptedConfigCopiedToDifferentPath(t *testing.T) {
	sourceDir := t.TempDir()
	source := filepath.Join(sourceDir, "config.json")
	cfg := config.Default()
	cfg.InterfaceName = "WLAN"
	cfg.AuthKey = "tskey-path-bound"
	if err := config.Save(source, cfg); err != nil {
		t.Fatal(err)
	}

	targetDir := t.TempDir()
	copyFile(t, source, filepath.Join(targetDir, "config.json"))
	if raw, err := os.ReadFile(filepath.Join(sourceDir, "vault.key")); err == nil {
		if err := os.WriteFile(filepath.Join(targetDir, "vault.key"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := config.Load(filepath.Join(targetDir, "config.json")); err == nil {
		t.Fatal("Load(copied config at different path) = nil, want authentication error")
	}
}

func decodeEnvelope(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("sealed config is not JSON: %v: %s", err, raw)
	}
	if format, _ := envelope["format"].(string); !strings.HasPrefix(format, "tailnet-") {
		t.Fatalf("unexpected envelope format: %v", envelope)
	}
	return envelope
}

func copyFile(t *testing.T, source, target string) {
	t.Helper()
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
