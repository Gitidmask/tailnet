package security

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

type testProtector struct{}

func (testProtector) Protect(plaintext []byte) ([]byte, error) {
	return append([]byte("test-protected:"), plaintext...), nil
}

func (testProtector) Unprotect(protected []byte) ([]byte, error) {
	const prefix = "test-protected:"
	if !bytes.HasPrefix(protected, []byte(prefix)) {
		return nil, errors.New("invalid protected data")
	}
	return bytes.Clone(protected[len(prefix):]), nil
}

func testParams() secure.Argon2Params {
	return secure.Argon2Params{Time: 1, Memory: 8 * 1024, Threads: 1, KeyLen: 32, SaltLen: 16}
}

func newTestManager(t *testing.T, now *time.Time) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	vault, err := secure.OpenVault(dir, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "security.json")
	manager, err := NewManager(Options{
		Path:       path,
		Vault:      vault,
		Params:     testParams(),
		SessionTTL: 5 * time.Minute,
		Now:        func() time.Time { return *now },
		Random:     rand.Reader,
	})
	if err != nil {
		t.Fatalf("NewManager() = %v", err)
	}
	return manager, path
}

func TestManagerSetupUnlockExpiryAndReset(t *testing.T) {
	now := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	manager, path := newTestManager(t, &now)
	if manager.PasswordConfigured() {
		t.Fatal("PasswordConfigured() = true before setup")
	}
	token, _, err := manager.SetupAdminPassword("correct horse battery")
	if err != nil {
		t.Fatalf("SetupAdminPassword() = %v", err)
	}
	if !manager.PasswordConfigured() || !manager.ValidateAdminToken(token) {
		t.Fatal("setup did not configure password or issue a valid token")
	}
	if _, _, err := manager.SetupAdminPassword("another password"); !errors.Is(err, ErrPasswordAlreadySet) {
		t.Fatalf("second SetupAdminPassword() error = %v, want ErrPasswordAlreadySet", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "correct horse battery") {
		t.Fatalf("security file contains plaintext password: %s", raw)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope["format"] != secure.EnvelopeFormat {
		t.Fatalf("security file is not a sealed envelope: %v, %s", err, raw)
	}

	unlocked, _, err := manager.UnlockAdmin("correct horse battery")
	if err != nil || !manager.ValidateAdminToken(unlocked) {
		t.Fatalf("UnlockAdmin(correct) = %q, %v", unlocked, err)
	}
	if _, _, err := manager.UnlockAdmin("wrong password"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("UnlockAdmin(wrong) error = %v, want ErrInvalidPassword", err)
	}
	now = now.Add(5*time.Minute + time.Second)
	if manager.ValidateAdminToken(unlocked) {
		t.Fatal("ValidateAdminToken(expired) = true")
	}
	if err := manager.Reset(); err != nil {
		t.Fatalf("Reset() = %v", err)
	}
	if manager.PasswordConfigured() {
		t.Fatal("PasswordConfigured() = true after Reset")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("security file remained after Reset: %v", err)
	}
	vault, err := secure.OpenVault(filepath.Dir(path), testProtector{})
	if err != nil {
		t.Fatalf("OpenVault() after Reset() = %v", err)
	}
	reloaded, err := NewManager(Options{
		Path:       path,
		Vault:      vault,
		Params:     testParams(),
		SessionTTL: time.Minute,
		Now:        func() time.Time { return now },
		Random:     rand.Reader,
	})
	if err != nil {
		t.Fatalf("NewManager() after Reset() = %v", err)
	}
	if reloaded.PasswordConfigured() {
		t.Fatal("PasswordConfigured() = true after reload")
	}
	if _, _, err := reloaded.SetupAdminPassword("new password 123"); err != nil {
		t.Fatalf("setup after Reset() = %v", err)
	}
}

func TestNewManagerRejectsTamperedFile(t *testing.T) {
	now := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	manager, path := newTestManager(t, &now)
	if _, _, err := manager.SetupAdminPassword("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-3] ^= 1
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	vault, err := secure.OpenVault(dir, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewManager(Options{Path: path, Vault: vault, Params: testParams(), SessionTTL: time.Minute}); err == nil {
		t.Fatal("NewManager(tampered) = nil, want error")
	}
}

func TestUnlockRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	manager, _ := newTestManager(t, &now)
	if _, _, err := manager.SetupAdminPassword("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, _, err := manager.UnlockAdmin("wrong password"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("attempt %d error = %v, want ErrInvalidPassword", i, err)
		}
	}
	if _, _, err := manager.UnlockAdmin("correct horse battery"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("UnlockAdmin during rate limit = %v, want ErrRateLimited", err)
	}
	now = now.Add(31 * time.Second)
	if _, _, err := manager.UnlockAdmin("correct horse battery"); err != nil {
		t.Fatalf("UnlockAdmin after rate limit = %v", err)
	}
}

func TestNewManagerFailsClosedWhenSecurityFileDeletedAfterSetup(t *testing.T) {
	now := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	manager, path := newTestManager(t, &now)
	if _, _, err := manager.SetupAdminPassword("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	vault, err := secure.OpenVault(filepath.Dir(path), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewManager(Options{
		Path:       path,
		Vault:      vault,
		Params:     testParams(),
		SessionTTL: time.Minute,
		Now:        func() time.Time { return now },
		Random:     rand.Reader,
	}); err == nil {
		t.Fatal("NewManager() after security file deletion = nil, want fail-closed error")
	}
}

func TestNewManagerRejectsClearedSecurityMarker(t *testing.T) {
	now := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	manager, path := newTestManager(t, &now)
	if _, _, err := manager.SetupAdminPassword("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Dir(path)
	vaultPath := filepath.Join(dir, secure.VaultFilename)
	raw, err := os.ReadFile(vaultPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("parse vault key: %v", err)
	}
	document["securityConfigured"] = false
	mutated, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vaultPath, append(mutated, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	vault, err := secure.OpenVault(dir, testProtector{})
	if err != nil {
		return
	}
	if _, err := NewManager(Options{
		Path:       path,
		Vault:      vault,
		Params:     testParams(),
		SessionTTL: time.Minute,
		Now:        func() time.Time { return now },
		Random:     rand.Reader,
	}); err == nil {
		t.Fatal("NewManager() accepted a cleared security marker after security file deletion")
	}
}
