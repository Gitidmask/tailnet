package securestate

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/metacubex/tailscale/ipn"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

func testStateKey() []byte {
	return bytes.Repeat([]byte{0x7a}, 32)
}

func TestStoreEncryptsStateAndRoundTrips(t *testing.T) {
	dir := t.TempDir()
	key := testStateKey()
	store, err := Open(dir, key)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	secret := []byte("node-private-state-secret")
	if err := store.WriteState("_current", secret); err != nil {
		t.Fatalf("WriteState() = %v", err)
	}
	raw, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, secret) {
		t.Fatalf("state file contains plaintext secret: %s", raw)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope["format"] != secure.EnvelopeFormat {
		t.Fatalf("state format = %v, want %s", envelope["format"], secure.EnvelopeFormat)
	}

	reopened, err := Open(dir, key)
	if err != nil {
		t.Fatalf("reopen Open() = %v", err)
	}
	got, err := reopened.ReadState("_current")
	if err != nil {
		t.Fatalf("ReadState() = %v", err)
	}
	if !bytes.Equal(got, secret) {
		t.Fatalf("ReadState() = %q, want %q", got, secret)
	}
	if err := reopened.WriteState("_current", nil); err != nil {
		t.Fatalf("WriteState(delete) = %v", err)
	}
	if _, err := reopened.ReadState("_current"); !errors.Is(err, ipn.ErrStateNotExist) {
		t.Fatalf("ReadState(deleted) error = %v, want ErrStateNotExist", err)
	}
}

func TestStoreRejectsTamperedAndCopiedState(t *testing.T) {
	dir := t.TempDir()
	key := testStateKey()
	store, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteState("_current", []byte("secret")); err != nil {
		t.Fatal(err)
	}

	otherDir := t.TempDir()
	raw, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(otherDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(otherDir, key); err == nil {
		t.Fatal("Open(copied state at another path) = nil, want authentication error")
	}

	raw[len(raw)-3] ^= 1
	if err := os.WriteFile(Path(dir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, key); err == nil {
		t.Fatal("Open(tampered state) = nil, want error")
	}
}

func TestMigrateLegacyEncryptsStateAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	key := testStateKey()
	legacy := []byte(`{"_current":"bm9kZS1zZWNyZXQ=","profile":"cHJvZmlsZQ=="}`)
	if err := os.WriteFile(Path(dir), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacy(dir, key); err != nil {
		t.Fatalf("MigrateLegacy() = %v", err)
	}
	migrated, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(migrated, []byte("bm9kZS1zZWNyZXQ=")) {
		t.Fatalf("migrated state still contains plaintext: %s", migrated)
	}
	var envelope map[string]any
	if err := json.Unmarshal(migrated, &envelope); err != nil || envelope["format"] != secure.EnvelopeFormat {
		t.Fatalf("migrated state is not sealed: %v, %s", err, migrated)
	}
	backup, err := os.ReadFile(BackupPath(dir))
	if err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if bytes.Contains(backup, []byte("bm9kZS1zZWNyZXQ=")) {
		t.Fatalf("backup contains plaintext: %s", backup)
	}
	if err := json.Unmarshal(backup, &envelope); err != nil || envelope["format"] != secure.EnvelopeFormat {
		t.Fatalf("backup is not sealed: %v, %s", err, backup)
	}
	store, err := Open(dir, key)
	if err != nil {
		t.Fatalf("Open(migrated) = %v", err)
	}
	got, err := store.ReadState("_current")
	if err != nil || string(got) != "node-secret" {
		t.Fatalf("ReadState() = %q, %v", got, err)
	}

	if err := os.WriteFile(Path(dir), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, key); err == nil {
		t.Fatal("Open(plaintext after migration) = nil, want error")
	}
}
