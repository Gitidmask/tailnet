package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

const (
	Version              = "0.1.1"
	DefaultListenAddr    = "127.0.0.1:7891"
	MaxForwards          = 64
	MaxProxyAuthBytes    = 255
	MaxPasswordFileBytes = 4096
	StoragePurpose       = "config"
	LegacyBackupSuffix   = ".v1.bak"
)

type Forward struct {
	Listen string `json:"listen"`
	Target string `json:"target"`
}

type ProxyAuth struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	PasswordFile string `json:"passwordFile"`
}

func (a ProxyAuth) Enabled() bool {
	return a.Username != "" || a.Password != "" || a.PasswordFile != ""
}

type ProxyAuthCredentials struct {
	Enabled  bool
	Username string
	Password string
}

type Config struct {
	InterfaceName          string    `json:"interfaceName"`
	ListenAddr             string    `json:"listenAddr"`
	Hostname               string    `json:"hostname"`
	AuthKey                string    `json:"authKey"`
	ControlURL             string    `json:"controlUrl"`
	StateDir               string    `json:"stateDir"`
	AcceptRoutes           bool      `json:"acceptRoutes"`
	ExitNode               string    `json:"exitNode"`
	ExitNodeAllowLANAccess bool      `json:"exitNodeAllowLanAccess"`
	Ephemeral              bool      `json:"ephemeral"`
	AllowPublic            bool      `json:"allowPublic"`
	Forwards               []Forward `json:"forwards"`
	ProxyAuth              ProxyAuth `json:"proxyAuth"`
}

type SecretPresence struct {
	AuthKey       bool `json:"authKeySet"`
	ProxyPassword bool `json:"proxyPasswordSet"`
}

func (c Config) SecretPresence() SecretPresence {
	return SecretPresence{
		AuthKey:       c.AuthKey != "",
		ProxyPassword: c.ProxyAuth.Password != "",
	}
}

func (c Config) Redacted() Config {
	c.AuthKey = ""
	c.ProxyAuth.Password = ""
	return c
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
	InterfaceName          *string    `json:"interfaceName"`
	ListenAddr             *string    `json:"listenAddr"`
	Hostname               *string    `json:"hostname"`
	AuthKey                *string    `json:"authKey"`
	ControlURL             *string    `json:"controlUrl"`
	StateDir               *string    `json:"stateDir"`
	AcceptRoutes           *bool      `json:"acceptRoutes"`
	ExitNode               *string    `json:"exitNode"`
	ExitNodeAllowLANAccess *bool      `json:"exitNodeAllowLANAccess"`
	Ephemeral              *bool      `json:"ephemeral"`
	AllowPublic            *bool      `json:"allowPublic"`
	Forwards               *[]Forward `json:"forwards"`
	ProxyAuth              *ProxyAuth `json:"proxyAuth"`
}

type Store struct {
	mu      sync.RWMutex
	path    string
	vault   *secure.Vault
	initErr error
	cfg     Config
}

func NewStore(path string, cfg Config) *Store {
	vault, err := secure.OpenVault(filepath.Dir(path), nil)
	if err != nil {
		return &Store{path: path, initErr: err, cfg: cloneConfig(cfg)}
	}
	return NewStoreWithVault(path, cfg, vault)
}

func NewStoreWithVault(path string, cfg Config, vault *secure.Vault) *Store {
	return &Store{path: path, vault: vault, cfg: cloneConfig(cfg)}
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Current() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func (s *Store) Save(cfg Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initErr != nil {
		return s.initErr
	}
	if s.vault == nil {
		return errors.New("config vault is not initialized")
	}
	if err := saveWithVault(s.path, s.vault, cfg); err != nil {
		return err
	}
	s.cfg = cloneConfig(cfg)
	return nil
}

func (s *Store) ClearAuthKey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	next.AuthKey = ""
	if s.initErr != nil {
		return s.initErr
	}
	if s.vault == nil {
		return errors.New("config vault is not initialized")
	}
	if err := saveWithVault(s.path, s.vault, next); err != nil {
		return err
	}
	s.cfg = cloneConfig(next)
	return nil
}

func (s *Store) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, target := range []string{s.path, s.path + LegacyBackupSuffix} {
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove %s: %w", target, err))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	s.cfg = Default()
	return nil
}

func Default() Config {
	return Config{
		ListenAddr:             DefaultListenAddr,
		ExitNodeAllowLANAccess: true,
		Forwards:               []Forward{},
	}
}

func Load(path string) (Config, error) {
	vault, err := secure.OpenVault(filepath.Dir(path), nil)
	if err != nil {
		return Config{}, fmt.Errorf("open config vault: %w", err)
	}
	return loadWithVault(path, vault)
}

func OpenStore(path string, vault *secure.Vault) (*Store, error) {
	if vault == nil {
		return nil, errors.New("config vault is required")
	}
	cfg, err := loadWithVault(path, vault)
	if err != nil {
		return nil, err
	}
	return NewStoreWithVault(path, cfg, vault), nil
}

func Peek(path string, vault *secure.Vault) (Config, error) {
	if vault == nil {
		return Config{}, errors.New("config vault is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	if secure.IsSealed(data) {
		plaintext, err := vault.Open(StoragePurpose, path, data)
		if err != nil {
			return Config{}, fmt.Errorf("decrypt config %s: %w", path, err)
		}
		return parseConfig(path, plaintext)
	}
	if vault.Existed() {
		return Config{}, fmt.Errorf("%w: %s", secure.ErrPlaintextRejected, path)
	}
	return parseConfig(path, data)
}

func Save(path string, cfg Config) error {
	vault, err := secure.OpenVault(filepath.Dir(path), nil)
	if err != nil {
		return fmt.Errorf("open config vault: %w", err)
	}
	return saveWithVault(path, vault, cfg)
}

func loadWithVault(path string, vault *secure.Vault) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	if secure.IsSealed(data) {
		plaintext, err := vault.Open(StoragePurpose, path, data)
		if err != nil {
			return Config{}, fmt.Errorf("decrypt config %s: %w", path, err)
		}
		return parseConfig(path, plaintext)
	}
	if vault.Existed() {
		return Config{}, fmt.Errorf("%w: %s", secure.ErrPlaintextRejected, path)
	}
	cfg, err := parseConfig(path, data)
	if err != nil {
		return Config{}, err
	}
	backupPath := path + LegacyBackupSuffix
	backup, err := vault.Seal(StoragePurpose, backupPath, data)
	if err != nil {
		return Config{}, fmt.Errorf("encrypt legacy config backup: %w", err)
	}
	if err := secure.WriteFileAtomic(backupPath, backup, 0o600); err != nil {
		return Config{}, fmt.Errorf("save legacy config backup: %w", err)
	}
	if err := saveWithVault(path, vault, cfg); err != nil {
		return Config{}, fmt.Errorf("migrate legacy config: %w", err)
	}
	return normalized(cfg), nil
}

func parseConfig(path string, data []byte) (Config, error) {
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	return normalized(cfg), nil
}

func saveWithVault(path string, vault *secure.Vault, cfg Config) error {
	if vault == nil {
		return errors.New("config vault is required")
	}
	cfg = normalized(cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')
	sealed, err := vault.Seal(StoragePurpose, path, data)
	if err != nil {
		return fmt.Errorf("encrypt config: %w", err)
	}
	return secure.WriteFileAtomic(path, sealed, 0o600)
}

func normalized(cfg Config) Config {
	if cfg.Forwards == nil {
		cfg.Forwards = []Forward{}
	}
	return cfg
}

func cloneConfig(cfg Config) Config {
	cfg.Forwards = append([]Forward{}, cfg.Forwards...)
	return cfg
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
	errs = append(errs, validateForwards(cfg)...)
	errs = append(errs, validateProxyAuth(cfg.ProxyAuth)...)
	if len(errs) == 0 {
		return nil
	}
	return &ValidationError{Errors: errs}
}

func validateForwards(cfg Config) []FieldError {
	var errs []FieldError
	if len(cfg.Forwards) > MaxForwards {
		errs = append(errs, FieldError{
			Field:   "forwards",
			Message: fmt.Sprintf("at most %d rules are allowed", MaxForwards),
		})
	}
	listenNorm, listenErr := normalizeLoopbackAddr(cfg.ListenAddr)
	seen := make(map[string]int, len(cfg.Forwards))
	for i, rule := range cfg.Forwards {
		listenField := fmt.Sprintf("forwards[%d].listen", i)
		norm, err := normalizeLoopbackAddr(rule.Listen)
		if err != nil {
			errs = append(errs, FieldError{Field: listenField, Message: err.Error()})
		} else {
			if listenErr == nil && norm == listenNorm {
				errs = append(errs, FieldError{
					Field:   listenField,
					Message: "listen address conflicts with listenAddr",
				})
			}
			if previous, exists := seen[norm]; exists {
				errs = append(errs, FieldError{
					Field:   listenField,
					Message: fmt.Sprintf("duplicates forwards[%d].listen", previous),
				})
			} else {
				seen[norm] = i
			}
		}
		if err := ValidateForwardTarget(rule.Target); err != nil {
			errs = append(errs, FieldError{
				Field:   fmt.Sprintf("forwards[%d].target", i),
				Message: err.Error(),
			})
		}
	}
	return errs
}

func validateProxyAuth(auth ProxyAuth) []FieldError {
	if !auth.Enabled() {
		return nil
	}
	var errs []FieldError
	if strings.TrimSpace(auth.Username) == "" {
		errs = append(errs, FieldError{
			Field:   "proxyAuth.username",
			Message: "must not be empty when proxy authentication is enabled",
		})
	}
	if len(auth.Username) > MaxProxyAuthBytes {
		errs = append(errs, FieldError{
			Field:   "proxyAuth.username",
			Message: fmt.Sprintf("must be at most %d bytes", MaxProxyAuthBytes),
		})
	}
	if len(auth.Password) > MaxProxyAuthBytes {
		errs = append(errs, FieldError{
			Field:   "proxyAuth.password",
			Message: fmt.Sprintf("must be at most %d bytes", MaxProxyAuthBytes),
		})
	}
	if strings.ContainsAny(auth.PasswordFile, "\r\n") || strings.ContainsRune(auth.PasswordFile, 0) {
		errs = append(errs, FieldError{
			Field:   "proxyAuth.passwordFile",
			Message: "must not contain CR, LF, or NUL bytes",
		})
	}
	if (auth.Password != "") == (auth.PasswordFile != "") {
		errs = append(errs, FieldError{
			Field:   "proxyAuth",
			Message: "exactly one of password or passwordFile must be set",
		})
	}
	return errs
}

func ResolveProxyAuth(auth ProxyAuth, configDir string) (ProxyAuthCredentials, error) {
	if errs := validateProxyAuth(auth); len(errs) > 0 {
		return ProxyAuthCredentials{}, &ValidationError{Errors: errs}
	}
	if !auth.Enabled() {
		return ProxyAuthCredentials{}, nil
	}
	password := auth.Password
	if auth.PasswordFile != "" {
		path := auth.PasswordFile
		if !filepath.IsAbs(path) {
			if configDir == "" {
				configDir = "."
			}
			path = filepath.Join(configDir, path)
		}
		file, err := os.Open(path)
		if err != nil {
			return ProxyAuthCredentials{}, fmt.Errorf("proxyAuth.passwordFile: read %s: %w", path, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(file, MaxPasswordFileBytes+1))
		closeErr := file.Close()
		if readErr != nil {
			return ProxyAuthCredentials{}, fmt.Errorf("proxyAuth.passwordFile: read %s: %w", path, readErr)
		}
		if closeErr != nil {
			return ProxyAuthCredentials{}, fmt.Errorf("proxyAuth.passwordFile: close %s: %w", path, closeErr)
		}
		if len(data) > MaxPasswordFileBytes {
			return ProxyAuthCredentials{}, fmt.Errorf("proxyAuth.passwordFile: exceeds %d bytes", MaxPasswordFileBytes)
		}
		password = string(data)
		if strings.HasSuffix(password, "\r\n") {
			password = password[:len(password)-2]
		} else if strings.HasSuffix(password, "\n") {
			password = password[:len(password)-1]
		}
		if password == "" {
			return ProxyAuthCredentials{}, errors.New("proxyAuth.passwordFile: password is empty")
		}
	}
	if password == "" {
		return ProxyAuthCredentials{}, errors.New("proxyAuth.password: must not be empty")
	}
	if len(password) > MaxProxyAuthBytes {
		return ProxyAuthCredentials{}, fmt.Errorf("proxyAuth.password: must be at most %d bytes", MaxProxyAuthBytes)
	}
	return ProxyAuthCredentials{
		Enabled:  true,
		Username: auth.Username,
		Password: password,
	}, nil
}

func ProxyProtocols() []string {
	return []string{"http", "socks5"}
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
	lowerHost := strings.ToLower(host)
	if lowerHost != "127.0.0.1" && lowerHost != "::1" && lowerHost != "localhost" {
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

func normalizeLoopbackAddr(addr string) (string, error) {
	if err := validateLoopbackAddr(addr, false); err != nil {
		return "", err
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	host = strings.ToLower(host)
	if host == "localhost" {
		host = "127.0.0.1"
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return "", errors.New("port must be numeric")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func ValidateForwardTarget(value string) error {
	if value == "" || strings.TrimSpace(value) != value || containsSpaceOrControl(value) ||
		strings.ContainsAny(value, "/?#@\\") {
		return errors.New("must be a valid host:port with an explicit port and no scheme, path, userinfo, or whitespace")
	}
	host, portText, err := net.SplitHostPort(value)
	if err != nil || host == "" {
		return errors.New("must be a valid host:port with an explicit port")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" {
			return errors.New("target IP must not include a zone")
		}
	} else if !isHostname(host) {
		return errors.New("target host is invalid")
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
	if err != nil || port < 1 || port > 65535 {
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
		case "forwards":
			var v []Forward
			if err := decodeStrictJSON(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			if v == nil {
				v = []Forward{}
			}
			next.Forwards = &v
		case "proxyAuth":
			var v ProxyAuth
			if err := decodeStrictJSON(value, &v); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
			next.ProxyAuth = &v
		default:
			return fmt.Errorf("unknown config field %q", key)
		}
	}
	*p = next
	return nil
}

func decodeStrictJSON(data []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("must contain a single JSON value")
	}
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
	if patch.Forwards != nil {
		next.Forwards = append([]Forward{}, (*patch.Forwards)...)
	}
	if patch.ProxyAuth != nil {
		next.ProxyAuth = *patch.ProxyAuth
	}
	next.Forwards = append([]Forward{}, next.Forwards...)
	return next
}

func PreserveMaskedProxyPassword(previous Config, patch Patch) Patch {
	if patch.ProxyAuth == nil {
		return patch
	}
	next := *patch.ProxyAuth
	if next.Password == "" &&
		next.PasswordFile == "" &&
		next.Username != "" &&
		previous.ProxyAuth.Password != "" {
		next.Password = previous.ProxyAuth.Password
	}
	patch.ProxyAuth = &next
	return patch
}

func AllowPublicChanged(before, after Config) bool {
	return before.AllowPublic != after.AllowPublic
}

func ListenChanged(before, after Config) bool {
	return before.ListenAddr != after.ListenAddr
}

func ForwardsChanged(before, after Config) bool {
	return !reflect.DeepEqual(before.Forwards, after.Forwards)
}

func ProxyAuthChanged(before, after Config) bool {
	return before.ProxyAuth != after.ProxyAuth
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
