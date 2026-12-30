package control

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	stdruntime "runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
	"github.com/Gitidmask/tailnet/core/internal/security"
)

const (
	maxBodyBytes       = 1 << 20
	controlReadTimeout = 10 * time.Second
	shutdownTimeout    = 5 * time.Second
	AdminTokenHeader   = "X-Tailnet-Admin-Token"
)

type Service interface {
	Interfaces() ([]bind.InterfaceInfo, error)
	Status(context.Context) (*runtime.Status, error)
	Settings() (config.Config, string, string)
	UpdateSettings(context.Context, config.Patch) (*runtime.Status, error)
	Login(context.Context) error
	Logout(context.Context) error
	SetExitNode(context.Context, string) (*runtime.Status, error)
	Ping(context.Context, netip.Addr) (*runtime.PingResult, error)
	Shutdown(context.Context) error
}

type AdminController interface {
	PasswordConfigured() bool
	SetupAdminPassword(string) (string, time.Time, error)
	UnlockAdmin(string) (string, time.Time, error)
	ValidateAdminToken(string) bool
	ResetSecurity(context.Context) error
}

type Server struct {
	service    Service
	admin      AdminController
	token      string
	listenAddr string
	logger     *log.Logger

	mu       sync.Mutex
	listener net.Listener
	server   *http.Server
}

func NewServer(service Service, admin AdminController, token, listenAddr string, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Server{
		service:    service,
		admin:      admin,
		token:      token,
		listenAddr: listenAddr,
		logger:     logger,
	}
}

func (s *Server) Start() error {
	if err := config.ValidateControlListenAddr(s.listenAddr); err != nil {
		return fmt.Errorf("invalid control listen address %q: %w", s.listenAddr, err)
	}
	listener, err := net.Listen("tcp", s.listenAddr)
	if err != nil {
		return fmt.Errorf("listen control API on %s: %w", s.listenAddr, err)
	}
	port, err := listenerPort(listener.Addr())
	if err != nil {
		_ = listener.Close()
		return err
	}
	srv := &http.Server{
		Handler:           NewHandler(s.service, s.admin, s.token, port, s.logger),
		ReadHeaderTimeout: controlReadTimeout,
	}

	s.mu.Lock()
	s.listener = listener
	s.server = srv
	s.mu.Unlock()

	go func() {
		err := srv.Serve(listener)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Printf("control: serve error: %v", err)
		}
	}()
	return nil
}

func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.server
	s.server = nil
	s.listener = nil
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return err
	}
	return nil
}

func listenerPort(addr net.Addr) (int, error) {
	tcpAddr, ok := addr.(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("control listener is not TCP: %T", addr)
	}
	return tcpAddr.Port, nil
}

type handler struct {
	service Service
	admin   AdminController
	token   string
	port    int
	logger  *log.Logger
}

func NewHandler(service Service, admin AdminController, token string, port int, logger *log.Logger) http.Handler {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &handler{
		service: service,
		admin:   admin,
		token:   token,
		port:    port,
		logger:  logger,
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !hostAllowed(r.Host, h.port) {
		h.writeError(w, http.StatusForbidden, "forbidden host")
		return
	}
	if len(r.Header.Values("Origin")) > 0 {
		h.writeError(w, http.StatusForbidden, "origin requests are not allowed")
		return
	}
	if !h.authorized(r) {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.ContentLength > maxBodyBytes {
		h.writeError(w, http.StatusBadRequest, "request body too large")
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		h.writeError(w, http.StatusNotFound, "not found")
		return
	}

	switch r.URL.Path {
	case "/api/health":
		if r.Method != http.MethodGet {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleHealth(w, r)
	case "/api/interfaces":
		if r.Method != http.MethodGet {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleInterfaces(w)
	case "/api/status":
		if r.Method != http.MethodGet {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleStatus(w, r)
	case "/api/security":
		if r.Method != http.MethodGet {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleSecurityGet(w)
	case "/api/admin/setup":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleAdminSetup(w, r)
	case "/api/admin/unlock":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleAdminUnlock(w, r)
	case "/api/admin/reset":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleAdminReset(w, r)
	case "/api/settings":
		switch r.Method {
		case http.MethodGet:
			h.handleSettingsGet(w)
		case http.MethodPut:
			h.handleSettingsPut(w, r)
		default:
			h.writeError(w, http.StatusNotFound, "not found")
		}
	case "/api/login":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleLogin(w, r)
	case "/api/logout":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleLogout(w, r)
	case "/api/exit-node":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleExitNode(w, r)
	case "/api/ping":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handlePing(w, r)
	case "/api/shutdown":
		if r.Method != http.MethodPost {
			h.writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.handleShutdown(w, r)
	default:
		h.writeError(w, http.StatusNotFound, "not found")
	}
}

func hostAllowed(host string, port int) bool {
	if port <= 0 {
		return false
	}
	host = strings.ToLower(strings.TrimSpace(host))
	portText := strconv.Itoa(port)
	return host == "127.0.0.1:"+portText ||
		host == "localhost:"+portText ||
		host == "[::1]:"+portText
}

func (h *handler) authorized(r *http.Request) bool {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || h.token == "" {
		return false
	}
	parts := strings.SplitN(values[0], " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(parts[1]), []byte(h.token)) == 1
}

func (h *handler) adminAuthorized(r *http.Request) bool {
	if h.admin == nil {
		return false
	}
	values := r.Header.Values(AdminTokenHeader)
	if len(values) != 1 {
		return false
	}
	return h.admin.ValidateAdminToken(strings.TrimSpace(values[0]))
}

func (h *handler) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if h.admin == nil {
		h.writeError(w, http.StatusServiceUnavailable, "administrator security is unavailable")
		return false
	}
	if !h.adminAuthorized(r) {
		h.writeError(w, http.StatusForbidden, "administrator password required")
		return false
	}
	return true
}

type healthMemory struct {
	AllocBytes     uint64 `json:"allocBytes"`
	HeapAllocBytes uint64 `json:"heapAllocBytes"`
	SysBytes       uint64 `json:"sysBytes"`
	NumGC          uint32 `json:"numGC"`
	LimitBytes     int64  `json:"limitBytes"`
}

type healthResponse struct {
	OK                 bool         `json:"ok"`
	Version            string       `json:"version"`
	State              string       `json:"state"`
	Online             bool         `json:"online"`
	InterfaceAvailable bool         `json:"interfaceAvailable"`
	ProxyListening     bool         `json:"proxyListening"`
	Protocols          []string     `json:"protocols"`
	ForwardsListening  int          `json:"forwardsListening"`
	ForwardsTotal      int          `json:"forwardsTotal"`
	Error              string       `json:"error"`
	Memory             healthMemory `json:"memory"`
}

func (h *handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	var stats stdruntime.MemStats
	stdruntime.ReadMemStats(&stats)
	response := healthResponse{
		Version:   config.Version,
		State:     "unknown",
		Protocols: config.ProxyProtocols(),
		Memory: healthMemory{
			AllocBytes:     stats.Alloc,
			HeapAllocBytes: stats.HeapAlloc,
			SysBytes:       stats.Sys,
			NumGC:          stats.NumGC,
			LimitBytes:     debug.SetMemoryLimit(-1),
		},
	}
	status, err := h.service.Status(r.Context())
	if err != nil {
		cfg, _, _ := h.service.Settings()
		response.Error = h.redactHealthError(err.Error(), cfg)
		h.writeJSON(w, http.StatusOK, response)
		return
	}
	if status == nil {
		response.Error = "status unavailable"
		h.writeJSON(w, http.StatusOK, response)
		return
	}
	response.State = status.State
	response.Online = status.Online
	response.InterfaceAvailable = status.Interface.Available
	response.ProxyListening = status.Proxy.Listening
	if len(status.Proxy.Protocols) > 0 {
		response.Protocols = append([]string(nil), status.Proxy.Protocols...)
	}
	response.ForwardsTotal = len(status.Forwards)
	for _, forward := range status.Forwards {
		if forward.Listening {
			response.ForwardsListening++
		}
	}
	response.Error = h.redactHealthError(
		joinHealthErrors(status.Error, status.Proxy.Error, status.Interface.Error),
		status.Config,
	)
	response.OK = status.State != runtime.StateFailed && response.Error == ""
	h.writeJSON(w, http.StatusOK, response)
}

func joinHealthErrors(values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, "; ")
}

func (h *handler) redactHealthError(message string, cfg config.Config) string {
	for _, secret := range []string{h.token, cfg.AuthKey, cfg.ProxyAuth.Password} {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "[redacted]")
		}
	}
	return message
}

func (h *handler) handleInterfaces(w http.ResponseWriter) {
	interfaces, err := h.service.Interfaces()
	if err != nil {
		h.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if interfaces == nil {
		interfaces = []bind.InterfaceInfo{}
	}
	h.writeJSON(w, http.StatusOK, struct {
		Interfaces []bind.InterfaceInfo `json:"interfaces"`
	}{Interfaces: interfaces})
}

func (h *handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.service.Status(r.Context())
	if err != nil {
		h.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if status == nil {
		h.writeError(w, http.StatusInternalServerError, "status unavailable")
		return
	}
	redacted := *status
	redacted.Secrets = status.Config.SecretPresence()
	redacted.Config = status.Config.Redacted()
	h.writeJSON(w, http.StatusOK, &redacted)
}

func (h *handler) handleSettingsGet(w http.ResponseWriter) {
	cfg, dataDir, configPath := h.service.Settings()
	h.writeJSON(w, http.StatusOK, struct {
		Config     config.Config         `json:"config"`
		Secrets    config.SecretPresence `json:"secrets"`
		DataDir    string                `json:"dataDir"`
		ConfigPath string                `json:"configPath"`
	}{
		Config:     cfg.Redacted(),
		Secrets:    cfg.SecretPresence(),
		DataDir:    dataDir,
		ConfigPath: configPath,
	})
}

func (h *handler) handleSettingsPut(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	var patch config.Patch
	if !h.decodeJSON(w, r, &patch) {
		return
	}
	status, err := h.service.UpdateSettings(r.Context(), patch)
	if err != nil {
		var validationErr *config.ValidationError
		if errors.As(err, &validationErr) {
			h.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.writeStatus(w, status)
}

func (h *handler) handleSecurityGet(w http.ResponseWriter) {
	if h.admin == nil {
		h.writeError(w, http.StatusServiceUnavailable, "administrator security is unavailable")
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		PasswordConfigured bool `json:"passwordConfigured"`
	}{PasswordConfigured: h.admin.PasswordConfigured()})
}

func (h *handler) handleAdminSetup(w http.ResponseWriter, r *http.Request) {
	if h.admin == nil {
		h.writeError(w, http.StatusServiceUnavailable, "administrator security is unavailable")
		return
	}
	var request struct {
		Password string `json:"password"`
	}
	if !h.decodeJSON(w, r, &request) {
		return
	}
	token, expires, err := h.admin.SetupAdminPassword(request.Password)
	if err != nil {
		switch {
		case errors.Is(err, security.ErrWeakPassword):
			h.writeError(w, http.StatusBadRequest, security.ErrWeakPassword.Error())
		case errors.Is(err, security.ErrPasswordAlreadySet):
			h.writeError(w, http.StatusConflict, security.ErrPasswordAlreadySet.Error())
		default:
			h.writeError(w, http.StatusInternalServerError, "configure administrator password")
		}
		return
	}
	h.writeAdminToken(w, token, expires)
}

func (h *handler) handleAdminUnlock(w http.ResponseWriter, r *http.Request) {
	if h.admin == nil {
		h.writeError(w, http.StatusServiceUnavailable, "administrator security is unavailable")
		return
	}
	var request struct {
		Password string `json:"password"`
	}
	if !h.decodeJSON(w, r, &request) {
		return
	}
	token, expires, err := h.admin.UnlockAdmin(request.Password)
	if err != nil {
		switch {
		case errors.Is(err, security.ErrPasswordNotSet):
			h.writeError(w, http.StatusConflict, security.ErrPasswordNotSet.Error())
		case errors.Is(err, security.ErrInvalidPassword):
			h.writeError(w, http.StatusForbidden, security.ErrInvalidPassword.Error())
		case errors.Is(err, security.ErrRateLimited):
			h.writeError(w, http.StatusTooManyRequests, security.ErrRateLimited.Error())
		default:
			h.writeError(w, http.StatusInternalServerError, "unlock administrator password")
		}
		return
	}
	h.writeAdminToken(w, token, expires)
}

func (h *handler) handleAdminReset(w http.ResponseWriter, r *http.Request) {
	if h.admin == nil {
		h.writeError(w, http.StatusServiceUnavailable, "administrator security is unavailable")
		return
	}
	var request struct {
		Confirm string `json:"confirm"`
	}
	if !h.decodeJSON(w, r, &request) {
		return
	}
	if request.Confirm != "RESET" {
		h.writeError(w, http.StatusBadRequest, "confirmation must be RESET")
		return
	}
	if err := h.admin.ResetSecurity(r.Context()); err != nil {
		h.writeError(w, http.StatusInternalServerError, "reset security data")
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func (h *handler) writeAdminToken(w http.ResponseWriter, token string, expires time.Time) {
	h.writeJSON(w, http.StatusOK, struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expiresAt"`
	}{
		Token:     token,
		ExpiresAt: expires.UTC().Format(time.RFC3339),
	})
}

func (h *handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !h.consumeBody(w, r) {
		return
	}
	if err := h.service.Login(r.Context()); err != nil {
		h.writeStateOrUpstreamError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func (h *handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	if !h.consumeBody(w, r) {
		return
	}
	if err := h.service.Logout(r.Context()); err != nil {
		h.writeStateOrUpstreamError(w, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func (h *handler) handleExitNode(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	var request struct {
		ExitNode *string `json:"exitNode"`
	}
	if !h.decodeJSON(w, r, &request) {
		return
	}
	if request.ExitNode == nil {
		h.writeError(w, http.StatusBadRequest, "exitNode is required")
		return
	}
	value := *request.ExitNode
	if err := config.ValidateExitNode(value); err != nil {
		h.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status, err := h.service.SetExitNode(r.Context(), value)
	if err != nil {
		var validationErr *config.ValidationError
		if errors.As(err, &validationErr) || errors.Is(err, runtime.ErrInvalidExitNode) {
			h.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, runtime.ErrNotRunning) {
			h.writeError(w, http.StatusConflict, err.Error())
			return
		}
		h.writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	h.writeStatus(w, status)
}

func (h *handler) handlePing(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Address *string `json:"address"`
	}
	if !h.decodeJSON(w, r, &request) {
		return
	}
	if request.Address == nil {
		h.writeError(w, http.StatusBadRequest, "address is required")
		return
	}
	addr, err := netip.ParseAddr(*request.Address)
	if err != nil || addr.Zone() != "" {
		h.writeError(w, http.StatusBadRequest, "address must be an IP literal")
		return
	}
	result, err := h.service.Ping(r.Context(), addr)
	if err != nil {
		if errors.Is(err, runtime.ErrNotRunning) {
			h.writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, runtime.ErrInvalidAddress) {
			h.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if result == nil {
		h.writeError(w, http.StatusBadGateway, "ping returned no result")
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *handler) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if !h.consumeBody(w, r) {
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := h.service.Shutdown(ctx); err != nil {
			h.logger.Printf("control: shutdown: %v", err)
		}
	}()
}

func (h *handler) consumeBody(w http.ResponseWriter, r *http.Request) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	if r.ContentLength > maxBodyBytes {
		h.writeError(w, http.StatusBadRequest, "request body too large")
		return false
	}
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	_, err := io.Copy(io.Discard, body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			h.writeError(w, http.StatusBadRequest, "request body too large")
		} else {
			h.writeError(w, http.StatusBadRequest, "invalid request body")
		}
		return false
	}
	return true
}

func (h *handler) decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	if r.Body == nil || r.Body == http.NoBody {
		h.writeError(w, http.StatusBadRequest, "request body must be valid JSON")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			h.writeError(w, http.StatusBadRequest, "request body too large")
		} else {
			h.writeError(w, http.StatusBadRequest, err.Error())
		}
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		h.writeError(w, http.StatusBadRequest, "request body must contain a single JSON value")
		return false
	}
	return true
}

func (h *handler) writeStateOrUpstreamError(w http.ResponseWriter, err error) {
	if errors.Is(err, runtime.ErrNotRunning) {
		h.writeError(w, http.StatusConflict, err.Error())
		return
	}
	h.writeError(w, http.StatusBadGateway, err.Error())
}

func (h *handler) writeStatus(w http.ResponseWriter, status *runtime.Status) {
	if status == nil {
		h.writeError(w, http.StatusInternalServerError, "status unavailable")
		return
	}
	redacted := *status
	redacted.Secrets = status.Config.SecretPresence()
	redacted.Config = status.Config.Redacted()
	h.writeJSON(w, http.StatusOK, struct {
		Status *runtime.Status `json:"status"`
	}{Status: &redacted})
}

func (h *handler) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (h *handler) writeError(w http.ResponseWriter, status int, message string) {
	if message == "" {
		message = http.StatusText(status)
	}
	h.writeJSON(w, status, struct {
		Error string `json:"error"`
	}{Error: message})
}
