package secure

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const (
	VaultFilename = "vault.key"
	vaultFormat   = "tailnet-vault-v1"
	vaultVersion  = 1
	vaultScope    = "current-user"
)

var ErrVaultKeyMissing = errors.New("vault key is missing")

type vaultFile struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Scope   string `json:"scope"`
	Blob    string `json:"blob"`
}

type vaultSecret struct {
	Key                []byte `json:"key"`
	SecurityConfigured bool   `json:"securityConfigured,omitempty"`
}

type Vault struct {
	mu                 sync.Mutex
	path               string
	protector          Protector
	existed            bool
	loaded             bool
	key                []byte
	securityConfigured bool
}

func OpenVault(dataDir string, protector Protector) (*Vault, error) {
	if protector == nil {
		protector = DefaultProtector()
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve vault directory: %w", err)
	}
	vault := &Vault{
		path:      filepath.Join(filepath.Clean(absolute), VaultFilename),
		protector: protector,
	}
	raw, err := os.ReadFile(vault.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return vault, nil
		}
		return nil, fmt.Errorf("read vault key: %w", err)
	}
	_, secret, err := vault.decode(raw)
	if err != nil {
		return nil, err
	}
	vault.existed = true
	vault.loaded = true
	vault.key = secret.Key
	vault.securityConfigured = secret.SecurityConfigured
	return vault, nil
}

func (v *Vault) Path() string {
	return v.path
}

func (v *Vault) Existed() bool {
	return v.existed
}

func (v *Vault) LoadKey() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.loaded {
		return append([]byte(nil), v.key...), nil
	}
	raw, err := os.ReadFile(v.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrVaultKeyMissing
		}
		return nil, fmt.Errorf("read vault key: %w", err)
	}
	_, secret, err := v.decode(raw)
	if err != nil {
		return nil, err
	}
	v.loaded = true
	v.key = secret.Key
	v.securityConfigured = secret.SecurityConfigured
	return append([]byte(nil), secret.Key...), nil
}

func (v *Vault) Key() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.loaded {
		return append([]byte(nil), v.key...), nil
	}
	if raw, err := os.ReadFile(v.path); err == nil {
		_, secret, decodeErr := v.decode(raw)
		if decodeErr != nil {
			return nil, decodeErr
		}
		v.loaded = true
		v.key = secret.Key
		v.securityConfigured = secret.SecurityConfigured
		return append([]byte(nil), secret.Key...), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read vault key: %w", err)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate vault key: %w", err)
	}
	protected, err := v.protectSecret(vaultSecret{Key: key})
	if err != nil {
		return nil, fmt.Errorf("protect vault key: %w", err)
	}
	payload, err := json.MarshalIndent(vaultFile{
		Format:  vaultFormat,
		Version: vaultVersion,
		Scope:   vaultScope,
		Blob:    base64.StdEncoding.EncodeToString(protected),
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode vault key: %w", err)
	}
	payload = append(payload, '\n')
	if err := WriteFileAtomic(v.path, payload, 0o600); err != nil {
		return nil, err
	}
	v.loaded = true
	v.key = key
	return append([]byte(nil), key...), nil
}

func (v *Vault) SecurityConfigured() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.securityConfigured
}

func (v *Vault) SetSecurityConfigured(configured bool) error {
	if configured {
		if _, err := v.Key(); err != nil {
			return err
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	raw, err := os.ReadFile(v.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !configured {
			v.securityConfigured = false
			return nil
		}
		return fmt.Errorf("read vault key: %w", err)
	}
	file, secret, err := v.decode(raw)
	if err != nil {
		return err
	}
	v.loaded = true
	v.key = secret.Key
	if secret.SecurityConfigured == configured {
		v.securityConfigured = configured
		return nil
	}
	secret.SecurityConfigured = configured
	protected, err := v.protectSecret(secret)
	if err != nil {
		return fmt.Errorf("protect vault key: %w", err)
	}
	file.Blob = base64.StdEncoding.EncodeToString(protected)
	payload, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode vault key: %w", err)
	}
	payload = append(payload, '\n')
	if err := WriteFileAtomic(v.path, payload, 0o600); err != nil {
		return err
	}
	v.securityConfigured = configured
	return nil
}

func (v *Vault) DeriveKey(purpose string) ([]byte, error) {
	master, err := v.Key()
	if err != nil {
		return nil, err
	}
	return deriveKey(master, purpose), nil
}

func (v *Vault) DeriveExistingKey(purpose string) ([]byte, error) {
	master, err := v.LoadKey()
	if err != nil {
		return nil, err
	}
	return deriveKey(master, purpose), nil
}

func (v *Vault) Seal(purpose, path string, plaintext []byte) ([]byte, error) {
	key, err := v.DeriveKey(purpose)
	if err != nil {
		return nil, err
	}
	return Seal(key, purpose, path, plaintext)
}

func (v *Vault) Open(purpose, path string, sealed []byte) ([]byte, error) {
	key, err := v.DeriveExistingKey(purpose)
	if err != nil {
		return nil, err
	}
	return Open(key, purpose, path, sealed)
}

func (v *Vault) protectSecret(secret vaultSecret) ([]byte, error) {
	plaintext, err := json.Marshal(secret)
	if err != nil {
		return nil, err
	}
	return v.protector.Protect(plaintext)
}

func (v *Vault) decode(raw []byte) (vaultFile, vaultSecret, error) {
	var file vaultFile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return vaultFile{}, vaultSecret{}, fmt.Errorf("invalid vault key file: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return vaultFile{}, vaultSecret{}, errors.New("invalid vault key file: trailing data")
	}
	if file.Format != vaultFormat || file.Version != vaultVersion || file.Scope != vaultScope || file.Blob == "" {
		return vaultFile{}, vaultSecret{}, errors.New("invalid vault key file metadata")
	}
	protected, err := base64.StdEncoding.DecodeString(file.Blob)
	if err != nil {
		return vaultFile{}, vaultSecret{}, fmt.Errorf("invalid vault key encoding: %w", err)
	}
	plaintext, err := v.protector.Unprotect(protected)
	if err != nil {
		return vaultFile{}, vaultSecret{}, fmt.Errorf("unprotect vault key: %w", err)
	}
	var secret vaultSecret
	secretDecoder := json.NewDecoder(bytes.NewReader(plaintext))
	secretDecoder.DisallowUnknownFields()
	if err := secretDecoder.Decode(&secret); err != nil {
		return vaultFile{}, vaultSecret{}, fmt.Errorf("invalid protected vault key: %w", err)
	}
	if err := secretDecoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return vaultFile{}, vaultSecret{}, errors.New("invalid protected vault key: trailing data")
	}
	if len(secret.Key) != 32 {
		return vaultFile{}, vaultSecret{}, errors.New("invalid vault key length")
	}
	return file, secret, nil
}

func deriveKey(master []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("tailnet-key-v1\x00"))
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}
