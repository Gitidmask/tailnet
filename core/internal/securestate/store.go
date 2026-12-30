package securestate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/metacubex/tailscale/ipn"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

const (
	Filename           = "tailscaled.state"
	LegacyBackupSuffix = ".v1.bak"
	statePurpose       = "tailscale-state"
)

var ErrStateCorrupt = errors.New("tailscale state is corrupt")

type Store struct {
	mu    sync.RWMutex
	dir   string
	path  string
	key   []byte
	cache map[ipn.StateKey][]byte
}

func Path(dir string) string {
	return filepath.Join(dir, Filename)
}

func BackupPath(dir string) string {
	return Path(dir) + LegacyBackupSuffix
}

func Reset(dir string) error {
	var errs []error
	for _, path := range []string{
		Path(dir),
		BackupPath(dir),
		filepath.Join(dir, "tailscaled.log.conf"),
	} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove %s: %w", path, err))
		}
	}
	return errors.Join(errs...)
}

func Open(dir string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, secure.ErrInvalidKey
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create state directory: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	cache, err := loadCache(dir, key, false)
	if err != nil {
		return nil, err
	}
	return &Store{
		dir:   dir,
		path:  Path(dir),
		key:   append([]byte(nil), key...),
		cache: cache,
	}, nil
}

func MigrateLegacy(dir string, key []byte) error {
	if len(key) != 32 {
		return secure.ErrInvalidKey
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	_, err := loadCache(dir, key, true)
	return err
}

func (s *Store) ReadState(id ipn.StateKey) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, ok := s.cache[id]
	if !ok {
		return nil, ipn.ErrStateNotExist
	}
	return bytes.Clone(value), nil
}

func (s *Store) WriteState(id ipn.StateKey, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bytes.Equal(s.cache[id], value) {
		return nil
	}
	if value == nil {
		delete(s.cache, id)
	} else {
		s.cache[id] = bytes.Clone(value)
	}
	plaintext, err := json.Marshal(s.cache)
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	sealed, err := secure.Seal(s.key, statePurpose, s.path, plaintext)
	if err != nil {
		return fmt.Errorf("encrypt state: %w", err)
	}
	if err := secure.WriteFileAtomic(s.path, sealed, 0o600); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	return nil
}

func loadCache(dir string, key []byte, allowPlaintext bool) (map[ipn.StateKey][]byte, error) {
	path := Path(dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[ipn.StateKey][]byte{}, nil
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	if secure.IsSealed(raw) {
		plaintext, err := secure.Open(key, statePurpose, path, raw)
		if err != nil {
			return nil, fmt.Errorf("decrypt state: %w", err)
		}
		return decodeCache(plaintext)
	}
	if _, err := decodeCache(raw); err != nil {
		return nil, err
	}
	if !allowPlaintext {
		return nil, fmt.Errorf("%w: %s", secure.ErrPlaintextRejected, path)
	}
	if err := migratePlaintext(dir, key, raw); err != nil {
		return nil, err
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read migrated state: %w", err)
	}
	plaintext, err := secure.Open(key, statePurpose, path, sealed)
	if err != nil {
		return nil, fmt.Errorf("decrypt migrated state: %w", err)
	}
	return decodeCache(plaintext)
}

func migratePlaintext(dir string, key []byte, plaintext []byte) error {
	if _, err := decodeCache(plaintext); err != nil {
		return err
	}
	backupPath := BackupPath(dir)
	backup, err := secure.Seal(key, statePurpose, backupPath, plaintext)
	if err != nil {
		return fmt.Errorf("encrypt state backup: %w", err)
	}
	if err := secure.WriteFileAtomic(backupPath, backup, 0o600); err != nil {
		return fmt.Errorf("save state backup: %w", err)
	}
	statePath := Path(dir)
	sealed, err := secure.Seal(key, statePurpose, statePath, plaintext)
	if err != nil {
		return fmt.Errorf("encrypt state: %w", err)
	}
	if err := secure.WriteFileAtomic(statePath, sealed, 0o600); err != nil {
		return fmt.Errorf("save migrated state: %w", err)
	}
	return nil
}

func decodeCache(raw []byte) (map[ipn.StateKey][]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var rawCache map[string][]byte
	if err := decoder.Decode(&rawCache); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", ErrStateCorrupt)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing data", ErrStateCorrupt)
	}
	if rawCache == nil {
		return nil, fmt.Errorf("%w: state must be an object", ErrStateCorrupt)
	}
	cache := make(map[ipn.StateKey][]byte, len(rawCache))
	for key, value := range rawCache {
		cache[ipn.StateKey(key)] = bytes.Clone(value)
	}
	return cache, nil
}
