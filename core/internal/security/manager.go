package security

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

const (
	Filename        = "security.json"
	securityFormat  = "tailnet-security-v1"
	securityPurpose = "security"
)

var (
	ErrPasswordAlreadySet = errors.New("administrator password is already configured")
	ErrInvalidPassword    = errors.New("invalid administrator password")
	ErrPasswordNotSet     = errors.New("administrator password is not configured")
	ErrRateLimited        = errors.New("too many administrator password attempts")
	ErrWeakPassword       = secure.ErrWeakPassword
)

type Options struct {
	Path       string
	Vault      *secure.Vault
	Params     secure.Argon2Params
	SessionTTL time.Duration
	Now        func() time.Time
	Random     io.Reader
}

type document struct {
	Format   string              `json:"format"`
	Version  int                 `json:"version"`
	Password secure.PasswordHash `json:"password"`
}

type Manager struct {
	mu           sync.Mutex
	path         string
	vault        *secure.Vault
	params       secure.Argon2Params
	now          func() time.Time
	random       io.Reader
	sessions     *secure.AdminSessions
	password     *secure.PasswordHash
	failures     int
	blockedUntil time.Time
}

func NewManager(opts Options) (*Manager, error) {
	if strings.TrimSpace(opts.Path) == "" {
		return nil, errors.New("security file path is required")
	}
	if opts.Vault == nil {
		return nil, errors.New("vault is required")
	}
	if opts.Params == (secure.Argon2Params{}) {
		opts.Params = secure.DefaultArgon2Params()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Random == nil {
		opts.Random = rand.Reader
	}
	manager := &Manager{
		path:     opts.Path,
		vault:    opts.Vault,
		params:   opts.Params,
		now:      opts.Now,
		random:   opts.Random,
		sessions: secure.NewAdminSessions(opts.SessionTTL, opts.Now, opts.Random),
	}
	raw, err := os.ReadFile(opts.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if opts.Vault.SecurityConfigured() {
				return nil, errors.New("administrator password was configured but security data is missing")
			}
			return manager, nil
		}
		return nil, fmt.Errorf("read security file: %w", err)
	}
	if !secure.IsSealed(raw) {
		return nil, errors.New("security file is not encrypted")
	}
	plaintext, err := opts.Vault.Open(securityPurpose, opts.Path, raw)
	if err != nil {
		return nil, fmt.Errorf("decrypt security file: %w", err)
	}
	var doc document
	decoder := json.NewDecoder(bytes.NewReader(plaintext))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse security file: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse security file: trailing data")
	}
	if doc.Format != securityFormat || doc.Version != 1 {
		return nil, errors.New("invalid security file metadata")
	}
	if err := secure.ValidatePasswordHash(doc.Password); err != nil {
		return nil, fmt.Errorf("invalid security file password hash: %w", err)
	}
	manager.password = &doc.Password
	if !opts.Vault.SecurityConfigured() {
		if err := opts.Vault.SetSecurityConfigured(true); err != nil {
			return nil, fmt.Errorf("record administrator security state: %w", err)
		}
	}
	return manager, nil
}

func (m *Manager) PasswordConfigured() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.password != nil
}

func (m *Manager) SetupAdminPassword(password string) (string, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.password != nil {
		return "", time.Time{}, ErrPasswordAlreadySet
	}
	hash, err := secure.HashPassword(password, m.params, m.random)
	if err != nil {
		return "", time.Time{}, err
	}
	payload, err := json.Marshal(document{
		Format:   securityFormat,
		Version:  1,
		Password: hash,
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("encode security file: %w", err)
	}
	sealed, err := m.vault.Seal(securityPurpose, m.path, payload)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("encrypt security file: %w", err)
	}
	if err := secure.WriteFileAtomic(m.path, sealed, 0o600); err != nil {
		return "", time.Time{}, fmt.Errorf("save security file: %w", err)
	}
	if err := m.vault.SetSecurityConfigured(true); err != nil {
		_ = os.Remove(m.path)
		return "", time.Time{}, fmt.Errorf("record administrator security state: %w", err)
	}
	m.password = &hash
	m.failures = 0
	m.blockedUntil = time.Time{}
	return m.sessions.Issue()
}

func (m *Manager) UnlockAdmin(password string) (string, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.password == nil {
		return "", time.Time{}, ErrPasswordNotSet
	}
	now := m.now()
	if m.blockedUntil.After(now) {
		return "", time.Time{}, ErrRateLimited
	}
	valid, err := secure.VerifyPassword(password, *m.password)
	if err != nil {
		return "", time.Time{}, err
	}
	if !valid {
		m.failures++
		if m.failures >= 5 {
			m.failures = 0
			m.blockedUntil = now.Add(30 * time.Second)
		}
		return "", time.Time{}, ErrInvalidPassword
	}
	m.failures = 0
	m.blockedUntil = time.Time{}
	return m.sessions.Issue()
}

func (m *Manager) ValidateAdminToken(token string) bool {
	return m.sessions.Validate(token)
}

func (m *Manager) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.Remove(m.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove security file: %w", err)
	}
	if err := m.vault.SetSecurityConfigured(false); err != nil {
		return fmt.Errorf("clear administrator security state: %w", err)
	}
	m.password = nil
	m.failures = 0
	m.blockedUntil = time.Time{}
	m.sessions.Clear()
	return nil
}

func SecurityPath(dataDir string) string {
	return filepath.Join(dataDir, Filename)
}
