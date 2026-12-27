package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	Version           = "0.1.0"
	DefaultListenAddr = "127.0.0.1:7891"
)

type Config struct {
	InterfaceName          string `json:"interfaceName"`
	ListenAddr             string `json:"listenAddr"`
	Hostname               string `json:"hostname"`
	AuthKey                string `json:"authKey"`
	ControlURL             string `json:"controlUrl"`
	StateDir               string `json:"stateDir"`
	AcceptRoutes           bool   `json:"acceptRoutes"`
	ExitNode               string `json:"exitNode"`
	ExitNodeAllowLANAccess bool   `json:"exitNodeAllowLanAccess"`
	Ephemeral              bool   `json:"ephemeral"`
	AllowPublic            bool   `json:"allowPublic"`
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type ValidationError struct {
	Errors []FieldError `json:"errors"`
}

func (e *ValidationError) Error() string {
	if e == nil || len(e.Errors) == 0 {
		return "invalid configuration"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, fieldErr := range e.Errors {
		parts = append(parts, fieldErr.Field+": "+fieldErr.Message)
	}
	return strings.Join(parts, "; ")
}

type Patch struct {
	InterfaceName          *string `json:"interfaceName"`
	ListenAddr             *string `json:"listenAddr"`
	Hostname               *string `json:"hostname"`
	AuthKey                *string `json:"authKey"`
	ControlURL             *string `json:"controlUrl"`
	StateDir               *string `json:"stateDir"`
	AcceptRoutes           *bool   `json:"acceptRoutes"`
	ExitNode               *string `json:"exitNode"`
	ExitNodeAllowLANAccess *bool   `json:"exitNodeAllowLANAccess"`
	Ephemeral              *bool   `json:"ephemeral"`
	AllowPublic            *bool   `json:"allowPublic"`
}

type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func NewStore(path string, cfg Config) *Store {
	return &Store{path: path, cfg: cfg}
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Current() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Store) Save(cfg Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := Save(s.path, cfg); err != nil {
		return err
	}
	s.cfg = cfg
	return nil
}

func (s *Store) ClearAuthKey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	next.AuthKey = ""
	s.cfg = next
	return Save(s.path, next)
}

func Default() Config {
	return Config{
		ListenAddr:             DefaultListenAddr,
		ExitNodeAllowLANAccess: true,
	}
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	return cfg, nil
}

func Save(path string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("set config permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temporary config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temporary config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temporary config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace config %s: %w", path, err)
	}
	return nil
}

func Validate(cfg Config) error {
	var errs []FieldError
	if cfg.InterfaceName != "" && strings.TrimSpace(cfg.InterfaceName) == "" {
		errs = append(errs, FieldError{
			Field:   "interfaceName",
			Message: "must be empty or a non-blank interface name",
		})
	}
	if err := ValidateListenAddr(cfg.ListenAddr); err != nil {
		errs = append(errs, FieldError{Field: "listenAddr", Message: err.Error()})
	}
	if err := validateControlURL(cfg.ControlURL); err != nil {
		errs = append(errs, FieldError{Field: "controlUrl", Message: err.Error()})
	}
	if err := ValidateExitNode(cfg.ExitNode); err != nil {
		errs = append(errs, FieldError{Field: "exitNode", Message: err.Error()})
	}
	if len(errs) == 0 {
		return nil
	}
	return &ValidationError{Errors: errs}
}

func ValidateListenAddr(addr string) error {
	return validateLoopbackAddr(addr, false)
}

func ValidateControlListenAddr(addr string) error {
	return validateLoopbackAddr(addr, true)
}

func validateLoopbackAddr(addr string, allowZeroPort bool) error {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("must be a loopback address with an explicit port")
	}
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return errors.New("host must be 127.0.0.1, localhost, or ::1")
	}
	if portText == "" {
		return errors.New("port is required")
	}
	for _, r := range portText {
		if r < '0' || r > '9' {
			return errors.New("port must be numeric")
		}
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port > 65535 || (!allowZeroPort && port < 1) {
		return errors.New("port must be between 1 and 65535")
	}
	return nil
}

func validateControlURL(value string) error {
	if value == "" {
		return nil
	}
	if strings.TrimSpace(value) != value {
		return errors.New("must not have leading or trailing whitespace")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return errors.New("must be an absolute http or https URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return errors.New("must be an absolute http or https URL with a host")
	}
	return nil
}

func ValidateExitNode(value string) error {
	if value == "" {
		return nil
	}
	if strings.TrimSpace(value) != value {
		return errors.New("must not have leading or trailing whitespace")
	}
	if strings.HasPrefix(value, "auto:") {
		expr := strings.TrimPrefix(value, "auto:")
		if expr == "" || containsSpaceOrControl(expr) {
			return errors.New("auto exit node expression must not be empty")
		}
		return nil
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		if addr.Zone() != "" {
			return errors.New("exit node IP must not include a zone")
		}
		return nil
	}
	if !isHostname(value) {
		return errors.New("must be empty, a peer hostname, an IP address, or auto:<expression>")
	}
	return nil
}

func isHostname(value string) bool {
	value = strings.TrimSuffix(value, ".")
	if value == "" || len(value) > 253 {
		return false
	}
	labels := strings.Split(value, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
				(r >= '0' && r <= '9') || r == '-' || r == '_' {
				continue
			}
			return false
		}
	}
	return true
}

func containsSpaceOrControl(value string) bool {
	for _, r := range value {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func (p *Patch) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("config patch must be a JSON object: %w", err)
	}
	if raw == nil {
		return errors.New("config patch must be a JSON object")
	}

	var next Patch
	for key, value := range raw {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("field %q must not be null", key)
		}
		switch key {
		case "interfaceName":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.InterfaceName = &v
		case "listenAddr":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.ListenAddr = &v
		case "hostname":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.Hostname = &v
		case "authKey":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.AuthKey = &v
		case "controlUrl":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.ControlURL = &v
		case "stateDir":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.StateDir = &v
		case "acceptRoutes":
			var v bool
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.AcceptRoutes = &v
		case "exitNode":
			var v string
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.ExitNode = &v
		case "exitNodeAllowLANAccess":
			var v bool
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.ExitNodeAllowLANAccess = &v
		case "ephemeral":
			var v bool
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.Ephemeral = &v
		case "allowPublic":
			var v bool
			if err := json.Unmarshal(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.AllowPublic = &v
		default:
			return fmt.Errorf("unknown config field %q", key)
		}
	}
	*p = next
	return nil
}

func ApplyPatch(base Config, patch Patch) Config {
	next := base
	if patch.InterfaceName != nil {
		next.InterfaceName = *patch.InterfaceName
	}
	if patch.ListenAddr != nil {
		next.ListenAddr = *patch.ListenAddr
	}
	if patch.Hostname != nil {
		next.Hostname = *patch.Hostname
	}
	if patch.AuthKey != nil {
		next.AuthKey = *patch.AuthKey
	}
	if patch.ControlURL != nil {
		next.ControlURL = *patch.ControlURL
	}
	if patch.StateDir != nil {
		next.StateDir = *patch.StateDir
	}
	if patch.AcceptRoutes != nil {
		next.AcceptRoutes = *patch.AcceptRoutes
	}
	if patch.ExitNode != nil {
		next.ExitNode = *patch.ExitNode
	}
	if patch.ExitNodeAllowLANAccess != nil {
		next.ExitNodeAllowLANAccess = *patch.ExitNodeAllowLANAccess
	}
	if patch.Ephemeral != nil {
		next.Ephemeral = *patch.Ephemeral
	}
	if patch.AllowPublic != nil {
		next.AllowPublic = *patch.AllowPublic
	}
	return next
}

func AllowPublicChanged(before, after Config) bool {
	return before.AllowPublic != after.AllowPublic
}

func ListenChanged(before, after Config) bool {
	return before.ListenAddr != after.ListenAddr
}

func RuntimeChanged(before, after Config) bool {
	return before.InterfaceName != after.InterfaceName ||
		before.Hostname != after.Hostname ||
		before.AuthKey != after.AuthKey ||
		before.ControlURL != after.ControlURL ||
		before.StateDir != after.StateDir ||
		before.AcceptRoutes != after.AcceptRoutes ||
		before.ExitNode != after.ExitNode ||
		before.ExitNodeAllowLANAccess != after.ExitNodeAllowLANAccess ||
		before.Ephemeral != after.Ephemeral
}

func ResolveDataDir(explicit string) (string, error) {
	value := explicit
	if value == "" {
		value = os.Getenv("TAILNET_DATA_DIR")
	}
	if value == "" {
		userConfigDir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve user config directory: %w", err)
		}
		value = filepath.Join(userConfigDir, "tailnet")
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("resolve data directory %s: %w", value, err)
	}
	return filepath.Clean(abs), nil
}

func StateDir(cfg Config, dataDir string) string {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return filepath.Join(dataDir, "state")
	}
	if filepath.IsAbs(cfg.StateDir) {
		return filepath.Clean(cfg.StateDir)
	}
	return filepath.Join(dataDir, cfg.StateDir)
}

func ConfigPath(dataDir string) string {
	return filepath.Join(dataDir, "config.json")
}

func LogPath(dataDir string) string {
	return filepath.Join(dataDir, "tailnet-core.log")
}
