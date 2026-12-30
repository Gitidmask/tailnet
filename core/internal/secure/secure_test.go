package secure

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeProtector struct {
	prefix string
}

func (p fakeProtector) Protect(plaintext []byte) ([]byte, error) {
	return append([]byte(p.prefix), plaintext...), nil
}

func (p fakeProtector) Unprotect(protected []byte) ([]byte, error) {
	if !bytes.HasPrefix(protected, []byte(p.prefix)) {
		return nil, errors.New("invalid protected data")
	}
	return bytes.Clone(protected[len(p.prefix):]), nil
}

func testKey() []byte {
	return bytes.Repeat([]byte{0x42}, 32)
}

func TestSealOpenRoundTripAndBindings(t *testing.T) {
	key := testKey()
	path := filepath.Join(t.TempDir(), "config.json")
	plaintext := []byte(`{"authKey":"tskey-secret"}`)
	sealed, err := Seal(key, "config", path, plaintext)
	if err != nil {
		t.Fatalf("Seal() = %v", err)
	}
	if !IsSealed(sealed) {
		t.Fatalf("IsSealed() = false for %s", sealed)
	}
	if bytes.Contains(sealed, plaintext) {
		t.Fatalf("sealed envelope contains plaintext: %s", sealed)
	}
	opened, err := Open(key, "config", path, sealed)
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	if !bytes.Equal(opened, plaintext) {
		t.Fatalf("Open() = %q, want %q", opened, plaintext)
	}
	if _, err := Open(key, "config", path+".other", sealed); err == nil {
		t.Fatal("Open(copied path) = nil, want error")
	}
	if _, err := Open(key, "state", path, sealed); err == nil {
		t.Fatal("Open(wrong purpose) = nil, want error")
	}
	if _, err := Open(append([]byte{1}, key[1:]...), "config", path, sealed); err == nil {
		t.Fatal("Open(wrong key) = nil, want error")
	}

	var envelope map[string]any
	if err := json.Unmarshal(sealed, &envelope); err != nil {
		t.Fatal(err)
	}
	ciphertext, _ := envelope["ciphertext"].(string)
	if !strings.HasPrefix(ciphertext, "A") {
		envelope["ciphertext"] = "A" + ciphertext[1:]
	} else {
		envelope["ciphertext"] = "B" + ciphertext[1:]
	}
	tampered, _ := json.Marshal(envelope)
	if _, err := Open(key, "config", path, tampered); err == nil {
		t.Fatal("Open(tampered) = nil, want error")
	}
}

func TestVaultProtectsKeyAndDerivesPurposeKeys(t *testing.T) {
	dir := t.TempDir()
	protector := fakeProtector{prefix: "protected:"}
	vault, err := OpenVault(dir, protector)
	if err != nil {
		t.Fatalf("OpenVault() = %v", err)
	}
	if vault.Existed() {
		t.Fatal("Existed() = true before key creation")
	}
	key, err := vault.Key()
	if err != nil {
		t.Fatalf("Key() = %v", err)
	}
	if len(key) != 32 {
		t.Fatalf("key length = %d, want 32", len(key))
	}
	again, err := vault.Key()
	if err != nil || !bytes.Equal(again, key) {
		t.Fatalf("second Key() = %x, %v", again, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, key) {
		t.Fatalf("vault file contains protected raw key: %s", raw)
	}
	var file struct {
		Blob string `json:"blob"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	protected, err := base64.StdEncoding.DecodeString(file.Blob)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(protected, []byte("protected:")) {
		t.Fatalf("vault key was not protected by protector: %x", protected)
	}

	reopened, err := OpenVault(dir, protector)
	if err != nil {
		t.Fatalf("reopen Vault() = %v", err)
	}
	if !reopened.Existed() {
		t.Fatal("Existed() = false after key creation")
	}
	reopenedKey, err := reopened.Key()
	if err != nil || !bytes.Equal(reopenedKey, key) {
		t.Fatalf("reopened Key() = %x, %v", reopenedKey, err)
	}
	configKey, err := reopened.DeriveKey("config")
	if err != nil {
		t.Fatal(err)
	}
	stateKey, err := reopened.DeriveKey("state")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(configKey, stateKey) {
		t.Fatal("purpose-derived keys must differ")
	}
	sealed, err := reopened.Seal("config", filepath.Join(dir, "config.json"), []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := reopened.Open("config", filepath.Join(dir, "config.json"), sealed)
	if err != nil || string(opened) != "hello" {
		t.Fatalf("Vault.Open() = %q, %v", opened, err)
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	params := Argon2Params{Time: 1, Memory: 8 * 1024, Threads: 1, KeyLen: 32, SaltLen: 16}
	if err := ValidateAdminPassword("short"); err == nil {
		t.Fatal("ValidateAdminPassword(short) = nil, want error")
	}
	hash, err := HashPassword("correct horse battery", params, rand.Reader)
	if err != nil {
		t.Fatalf("HashPassword() = %v", err)
	}
	if hash.Algorithm != "argon2id" || hash.Salt == "" || hash.Hash == "" {
		t.Fatalf("hash = %+v", hash)
	}
	if strings.Contains(hash.Salt, "correct horse") || strings.Contains(hash.Hash, "correct horse") {
		t.Fatal("password hash contains plaintext password")
	}
	ok, err := VerifyPassword("correct horse battery", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = %v, %v", ok, err)
	}
	ok, err = VerifyPassword("wrong password", hash)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("VerifyPassword(wrong) = true")
	}
}

func TestAdminSessionsExpireAndClear(t *testing.T) {
	now := time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC)
	sessions := NewAdminSessions(5*time.Minute, func() time.Time { return now }, rand.Reader)
	token, expires, err := sessions.Issue()
	if err != nil {
		t.Fatalf("Issue() = %v", err)
	}
	if !expires.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("expires = %v", expires)
	}
	if !sessions.Validate(token) {
		t.Fatal("Validate(fresh) = false")
	}
	now = now.Add(5*time.Minute + time.Second)
	if sessions.Validate(token) {
		t.Fatal("Validate(expired) = true")
	}
	token, _, err = sessions.Issue()
	if err != nil {
		t.Fatal(err)
	}
	sessions.Clear()
	if sessions.Validate(token) {
		t.Fatal("Validate(after Clear) = true")
	}
}
