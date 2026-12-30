package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/tailscale/ipn"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/control"
	"github.com/Gitidmask/tailnet/core/internal/proxy"
	"github.com/Gitidmask/tailnet/core/internal/runtime"
	"github.com/Gitidmask/tailnet/core/internal/secure"
	"github.com/Gitidmask/tailnet/core/internal/securestate"
	"github.com/Gitidmask/tailnet/core/internal/security"
)

type Options struct {
	DataDir           string
	ConfigPath        string
	ControlListen     string
	ControlToken      string
	Logger            *log.Logger
	PollInterval      time.Duration
	StatusTimeout     time.Duration
	ValidateInterface func(string) (bind.InterfaceInfo, error)
	NewBackend        runtime.BackendFactory
	Protector         secure.Protector
	Vault             *secure.Vault
	Security          *security.Manager
}

type App struct {
	opts       Options
	dataDir    string
	configPath string
	logger     *log.Logger
	store      *config.Store
	vault      *secure.Vault
	security   *security.Manager
	proxy      *proxy.Server
	runtime    *runtime.Manager
	control    *control.Server

	settingsMu   sync.Mutex
	mu           sync.RWMutex
	configErr    string
	runtimeOn    bool
	shuttingDown bool

	shutdownOnce sync.Once
	shutdownErr  error
	done         chan struct{}
}

type proxyBridge struct {
	server *proxy.Server
}

func (b proxyBridge) Start(address string) error {
	return b.server.Start(address)
}

func (b proxyBridge) Stop() error {
	return b.server.Stop()
}

func (b proxyBridge) Status(address string) runtime.ProxyStatus {
	status := b.server.Status(address)
	return runtime.ProxyStatus{
		Listening: status.Listening,
		Address:   status.Address,
		Protocols: status.Protocols,
		Error:     status.Error,
	}
}

func (b proxyBridge) ForwardsStatus() []runtime.ForwardStatus {
	statuses := b.server.ForwardsStatus()
	result := make([]runtime.ForwardStatus, 0, len(statuses))
	for _, status := range statuses {
		result = append(result, runtime.ForwardStatus{
			Listen:    status.Listen,
			Target:    status.Target,
			Listening: status.Listening,
			Error:     status.Error,
		})
	}
	return result
}

type runtimeDialer struct {
	manager *runtime.Manager
}

func (d *runtimeDialer) Plan(ctx context.Context, network, addr string) (proxy.Plan, error) {
	plan, err := d.manager.Plan(ctx, network, addr)
	if err != nil {
		return proxy.Plan{}, err
	}
	return proxy.Plan{
		AddrPort:     plan.AddrPort,
		ViaTailscale: plan.ViaTailscale,
	}, nil
}

func (d *runtimeDialer) DialResolved(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error) {
	return d.manager.DialResolved(ctx, network, addr)
}

func New(opts Options) (*App, error) {
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.DataDir == "" {
		return nil, errors.New("data directory is required")
	}
	if opts.ControlListen == "" {
		opts.ControlListen = "127.0.0.1:0"
	}
	dataDir, err := filepath.Abs(opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	dataDir = filepath.Clean(dataDir)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory %s: %w", dataDir, err)
	}
	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = config.ConfigPath(dataDir)
	} else {
		configPath, err = filepath.Abs(configPath)
		if err != nil {
			return nil, fmt.Errorf("resolve config path: %w", err)
		}
		configPath = filepath.Clean(configPath)
	}

	vault := opts.Vault
	if vault == nil {
		opened, err := secure.OpenVault(dataDir, opts.Protector)
		if err != nil {
			return nil, fmt.Errorf("open vault: %w", err)
		}
		vault = opened
	}

	cfg := config.Default()
	store, loadErr := config.OpenStore(configPath, vault)
	configErr := ""
	if loadErr != nil {
		if errors.Is(loadErr, secure.ErrVaultKeyMissing) {
			return nil, fmt.Errorf("configuration encryption key is unavailable: %w", loadErr)
		}
		configErr = loadErr.Error()
		store = config.NewStoreWithVault(configPath, cfg, vault)
	} else {
		cfg = store.Current()
		if err := config.Validate(cfg); err != nil {
			configErr = err.Error()
		}
	}
	stateKey, err := vault.DeriveKey("state")
	if err != nil {
		return nil, fmt.Errorf("derive state encryption key: %w", err)
	}
	if !vault.Existed() && loadErr == nil {
		stateDir := config.StateDir(cfg, dataDir)
		if err := securestate.MigrateLegacy(stateDir, stateKey); err != nil {
			configErr = joinMessages(configErr, fmt.Sprintf("migrate tailscale state: %v", err))
		}
	}

	securityManager := opts.Security
	if securityManager == nil {
		securityManager, err = security.NewManager(security.Options{
			Path:  security.SecurityPath(dataDir),
			Vault: vault,
		})
		if err != nil {
			return nil, fmt.Errorf("load administrator security: %w", err)
		}
	}

	dialer := &runtimeDialer{}
	proxyServer := proxy.New(dialer, cfg.AllowPublic, opts.Logger)
	proxyServer.Configure(cfg, filepath.Dir(configPath))
	manager := runtime.NewManager(runtime.Options{
		Store:             store,
		DataDir:           dataDir,
		Proxy:             proxyBridge{server: proxyServer},
		Logger:            opts.Logger,
		ValidateInterface: opts.ValidateInterface,
		NewBackend:        opts.NewBackend,
		NewStateStore: func(stateDir string) (ipn.StateStore, error) {
			return securestate.Open(stateDir, stateKey)
		},
		PollInterval:  opts.PollInterval,
		StatusTimeout: opts.StatusTimeout,
	})
	dialer.manager = manager

	app := &App{
		opts:       opts,
		dataDir:    dataDir,
		configPath: configPath,
		logger:     opts.Logger,
		store:      store,
		vault:      vault,
		security:   securityManager,
		proxy:      proxyServer,
		runtime:    manager,
		configErr:  configErr,
		done:       make(chan struct{}),
	}
	app.control = control.NewServer(app, app, opts.ControlToken, opts.ControlListen, opts.Logger)
	if configErr != "" {
		opts.Logger.Printf("server: configuration error: %s", configErr)
	}
	return app, nil
}

func (a *App) StartControl() error {
	return a.control.Start()
}

func (a *App) ControlAddress() string {
	return a.control.Addr()
}

func (a *App) StartRuntime(ctx context.Context) error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.startRuntimeLocked(ctx)
}

func (a *App) startRuntimeLocked(ctx context.Context) error {
	a.mu.RLock()
	configErr := a.configErr
	started := a.runtimeOn
	shuttingDown := a.shuttingDown
	a.mu.RUnlock()
	if shuttingDown {
		return errors.New("server is shutting down")
	}
	if started {
		return nil
	}
	if configErr != "" {
		return errors.New(configErr)
	}
	err := a.runtime.Start(ctx)
	a.mu.Lock()
	a.runtimeOn = true
	a.mu.Unlock()
	return err
}

func (a *App) Status(ctx context.Context) (*runtime.Status, error) {
	status, err := a.runtime.Status(ctx)
	if err != nil {
		return nil, err
	}
	a.mu.RLock()
	configErr := a.configErr
	a.mu.RUnlock()
	if configErr != "" {
		if status.State != runtime.StateUnconfigured {
			status.State = runtime.StateFailed
		}
		status.Online = false
		status.Proxy.Listening = false
		for i := range status.Forwards {
			status.Forwards[i].Listening = false
		}
		if len(status.Proxy.Protocols) == 0 {
			status.Proxy.Protocols = config.ProxyProtocols()
		}
		status.Error = joinMessages(configErr, status.Error)
	}
	return status, nil
}

func (a *App) Interfaces() ([]bind.InterfaceInfo, error) {
	return bind.ListInterfaces()
}

func (a *App) Settings() (config.Config, string, string) {
	return a.store.Current(), a.dataDir, a.configPath
}

func (a *App) UpdateSettings(ctx context.Context, patch config.Patch) (*runtime.Status, error) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.mu.RLock()
	shuttingDown := a.shuttingDown
	a.mu.RUnlock()
	if shuttingDown {
		return nil, errors.New("server is shutting down")
	}

	previous := a.store.Current()
	patch = config.PreserveMaskedProxyPassword(previous, patch)
	next := config.ApplyPatch(previous, patch)
	if err := config.Validate(next); err != nil {
		return nil, err
	}
	if err := a.store.Save(next); err != nil {
		return nil, err
	}
	a.mu.Lock()
	wasBlocked := a.configErr != ""
	a.configErr = ""
	started := a.runtimeOn
	a.mu.Unlock()

	runtimeChanged := config.RuntimeChanged(previous, next)
	listenChanged := config.ListenChanged(previous, next)
	allowPublicChanged := config.AllowPublicChanged(previous, next)
	forwardsChanged := config.ForwardsChanged(previous, next) || patch.Forwards != nil
	proxyAuthChanged := config.ProxyAuthChanged(previous, next) || patch.ProxyAuth != nil
	if allowPublicChanged {
		a.proxy.SetAllowPublic(next.AllowPublic)
	}
	configDir := filepath.Dir(a.configPath)

	if !started {
		a.proxy.Configure(next, configDir)
		a.mu.Lock()
		a.runtimeOn = true
		a.mu.Unlock()
		if err := a.runtime.Start(ctx); err != nil {
			a.logf("server: start runtime: %v", err)
		}
	} else if runtimeChanged || wasBlocked {
		a.proxy.Configure(next, configDir)
		if err := a.runtime.Restart(ctx); err != nil {
			a.logf("server: restart runtime: %v", err)
		}
	} else {
		if proxyAuthChanged {
			if err := a.proxy.SetProxyAuth(next.ProxyAuth); err != nil {
				a.logf("server: apply proxy authentication: %v", err)
			}
		}
		if forwardsChanged && !listenChanged {
			a.proxy.SetForwards(next.Forwards)
		}
		if listenChanged {
			if forwardsChanged {
				a.proxy.SetForwards(nil)
			}
			if err := a.proxy.Rebind(next.ListenAddr); err != nil {
				a.logf("server: rebind proxy: %v", err)
			}
			if forwardsChanged {
				a.proxy.SetForwards(next.Forwards)
			}
		}
	}
	return a.Status(ctx)
}

func (a *App) PasswordConfigured() bool {
	return a.security != nil && a.security.PasswordConfigured()
}

func (a *App) SetupAdminPassword(password string) (string, time.Time, error) {
	if a.security == nil {
		return "", time.Time{}, errors.New("administrator security is unavailable")
	}
	return a.security.SetupAdminPassword(password)
}

func (a *App) UnlockAdmin(password string) (string, time.Time, error) {
	if a.security == nil {
		return "", time.Time{}, errors.New("administrator security is unavailable")
	}
	return a.security.UnlockAdmin(password)
}

func (a *App) ValidateAdminToken(token string) bool {
	return a.security != nil && a.security.ValidateAdminToken(token)
}

func (a *App) ResetSecurity(ctx context.Context) error {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.mu.RLock()
	shuttingDown := a.shuttingDown
	a.mu.RUnlock()
	if shuttingDown {
		return errors.New("server is shutting down")
	}

	previous := a.store.Current()
	stateDir := config.StateDir(previous, a.dataDir)
	var errs []error
	if err := a.runtime.Stop(ctx); err != nil {
		errs = append(errs, fmt.Errorf("stop runtime: %w", err))
	}
	if err := securestate.Reset(stateDir); err != nil {
		errs = append(errs, fmt.Errorf("reset tailscale state: %w", err))
	}
	if err := a.store.Reset(); err != nil {
		errs = append(errs, fmt.Errorf("reset config: %w", err))
	}
	if a.security != nil {
		if err := a.security.Reset(); err != nil {
			errs = append(errs, fmt.Errorf("reset administrator security: %w", err))
		}
	}
	a.proxy.Configure(config.Default(), filepath.Dir(a.configPath))
	a.mu.Lock()
	a.configErr = ""
	a.runtimeOn = false
	a.mu.Unlock()
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (a *App) SetExitNode(ctx context.Context, value string) (*runtime.Status, error) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.mu.RLock()
	shuttingDown := a.shuttingDown
	a.mu.RUnlock()
	if shuttingDown {
		return nil, errors.New("server is shutting down")
	}

	if err := config.ValidateExitNode(value); err != nil {
		return nil, fmt.Errorf("%w: %v", runtime.ErrInvalidExitNode, err)
	}
	previous := a.store.Current()
	next := previous
	next.ExitNode = value
	if err := config.Validate(next); err != nil {
		return nil, err
	}
	if err := a.store.Save(next); err != nil {
		return nil, err
	}
	a.mu.Lock()
	wasBlocked := a.configErr != ""
	a.configErr = ""
	started := a.runtimeOn
	a.mu.Unlock()

	switch {
	case !started:
		a.mu.Lock()
		a.runtimeOn = true
		a.mu.Unlock()
		if err := a.runtime.Start(ctx); err != nil {
			a.logf("server: start runtime: %v", err)
		}
	case wasBlocked:
		if err := a.runtime.Restart(ctx); err != nil {
			a.logf("server: restart runtime: %v", err)
		}
	default:
		if err := a.runtime.ApplyExitNode(ctx, value); err != nil {
			return nil, err
		}
	}
	return a.Status(ctx)
}

func (a *App) Login(ctx context.Context) error {
	return a.runtime.Login(ctx)
}

func (a *App) Logout(ctx context.Context) error {
	return a.runtime.Logout(ctx)
}

func (a *App) Ping(ctx context.Context, address netip.Addr) (*runtime.PingResult, error) {
	return a.runtime.Ping(ctx, address)
}

func (a *App) Shutdown(ctx context.Context) error {
	a.shutdownOnce.Do(func() {
		defer close(a.done)
		a.mu.Lock()
		a.shuttingDown = true
		a.mu.Unlock()
		a.settingsMu.Lock()
		var errs []error
		if err := a.proxy.Stop(); err != nil {
			errs = append(errs, fmt.Errorf("stop proxy: %w", err))
		}
		if err := a.runtime.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop runtime: %w", err))
		}
		a.settingsMu.Unlock()
		controlCtx := ctx
		var cancel context.CancelFunc
		if _, ok := ctx.Deadline(); !ok {
			controlCtx, cancel = context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
		}
		if err := a.control.Shutdown(controlCtx); err != nil {
			errs = append(errs, fmt.Errorf("stop control API: %w", err))
		}
		a.mu.Lock()
		a.shutdownErr = errors.Join(errs...)
		a.mu.Unlock()
	})
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.shutdownErr
}

func (a *App) Done() <-chan struct{} {
	return a.done
}

func (a *App) logf(format string, args ...any) {
	if a.logger != nil {
		a.logger.Printf(format, args...)
	}
}

func joinMessages(values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		parts = append(parts, value)
	}
	return strings.Join(parts, "; ")
}
