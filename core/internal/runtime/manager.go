package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
)

const (
	defaultPollInterval  = time.Second
	defaultStatusTimeout = 5 * time.Second
	loginTimeout         = 30 * time.Second
	pingTimeout          = 5 * time.Second
)

func NewManager(opts Options) *Manager {
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.ValidateInterface == nil {
		opts.ValidateInterface = bind.Validate
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = defaultPollInterval
	}
	if opts.StatusTimeout <= 0 {
		opts.StatusTimeout = defaultStatusTimeout
	}
	manager := &Manager{
		opts:          opts,
		statusTimeout: opts.StatusTimeout,
		state:         StateStarting,
	}
	cfg := manager.currentConfig()
	manager.interfaceInfo = bind.InterfaceInfo{Name: cfg.InterfaceName}
	if cfg.InterfaceName == "" {
		manager.state = StateUnconfigured
		manager.interfaceInfo = bind.InterfaceInfo{}
	}
	return manager
}

func (m *Manager) Start(ctx context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.resetLocked("")
	return m.startConfiguredLocked(ctx)
}

func (m *Manager) Restart(ctx context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.resetLocked("")
	return m.startConfiguredLocked(ctx)
}

func (m *Manager) Stop(context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.resetLocked(StateStopped)
	return nil
}

func (m *Manager) Active() bool {
	return m.snapshot().active
}

func (m *Manager) resetLocked(finalState string) {
	m.mu.Lock()
	cancel := m.monitorCancel
	m.monitorCancel = nil
	m.generation++
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.stopActiveLocked()

	cfg := m.currentConfig()
	m.mu.Lock()
	m.backend = nil
	m.active = false
	m.backendState = ""
	m.runtimeErr = ""
	m.prefsErr = ""
	m.proxyErr = ""
	m.prefsApplied = false
	m.waitingInterface = false
	m.interfaceInfo = bind.InterfaceInfo{Name: cfg.InterfaceName}
	m.interfaceOK = false
	m.interfaceErr = ""
	if cfg.InterfaceName == "" {
		m.state = StateUnconfigured
		m.interfaceInfo = bind.InterfaceInfo{}
	} else if finalState != "" {
		m.state = finalState
	} else {
		m.state = StateStarting
	}
	m.mu.Unlock()
}

func (m *Manager) startConfiguredLocked(ctx context.Context) error {
	cfg := m.currentConfig()
	if cfg.InterfaceName == "" {
		return nil
	}
	m.mu.Lock()
	gen := m.generation
	monitorCtx, cancel := context.WithCancel(context.Background())
	m.monitorCancel = cancel
	m.state = StateStarting
	m.mu.Unlock()
	go m.monitorLoop(monitorCtx, gen)

	info, err := m.validateAllowedInterface(cfg.InterfaceName)
	if err != nil {
		wrapped := fmt.Errorf("interface %q unavailable: %w", cfg.InterfaceName, err)
		m.mu.Lock()
		if gen == m.generation {
			m.interfaceInfo = bind.InterfaceInfo{Name: cfg.InterfaceName}
			m.interfaceOK = false
			m.interfaceErr = err.Error()
			m.runtimeErr = wrapped.Error()
			m.state = StateFailed
			m.waitingInterface = true
		}
		m.mu.Unlock()
		m.logf("runtime: %v", wrapped)
		return wrapped
	}
	m.mu.Lock()
	if gen == m.generation {
		m.interfaceInfo = info
		m.interfaceOK = true
		m.interfaceErr = ""
		m.waitingInterface = false
	}
	m.mu.Unlock()

	if err := m.startActiveLocked(ctx, cfg, info); err != nil {
		return err
	}
	m.reconcileActiveLocked(ctx, gen, cfg)
	return nil
}

func (m *Manager) startActiveLocked(ctx context.Context, cfg config.Config, info bind.InterfaceInfo) error {
	stateDir := config.StateDir(cfg, m.opts.DataDir)
	var backend Backend
	if m.opts.NewBackend != nil {
		backend = m.opts.NewBackend(info, cfg, stateDir, m.opts.Logger)
	} else {
		if m.opts.NewStateStore == nil {
			err := errors.New("encrypted state store factory is not configured")
			m.mu.Lock()
			m.runtimeErr = err.Error()
			m.state = StateFailed
			m.mu.Unlock()
			m.logf("runtime: %v", err)
			return err
		}
		store, err := m.opts.NewStateStore(stateDir)
		if err != nil {
			wrapped := fmt.Errorf("open encrypted state in %s: %w", stateDir, err)
			m.mu.Lock()
			m.runtimeErr = wrapped.Error()
			m.backendState = ""
			m.state = StateFailed
			m.mu.Unlock()
			m.logf("runtime: %v", wrapped)
			return wrapped
		}
		backend = newTSNetBackend(info, cfg, stateDir, store, m.opts.Logger)
	}
	if backend == nil {
		err := errors.New("backend factory returned nil")
		m.mu.Lock()
		m.runtimeErr = err.Error()
		m.state = StateFailed
		m.mu.Unlock()
		return err
	}
	if err := backend.Start(); err != nil {
		wrapped := fmt.Errorf("start tsnet: %w", err)
		m.mu.Lock()
		m.runtimeErr = wrapped.Error()
		m.backendState = ""
		m.state = StateFailed
		m.mu.Unlock()
		m.logf("runtime: %v", wrapped)
		return wrapped
	}
	m.mu.Lock()
	m.backend = backend
	m.active = true
	m.backendState = "Starting"
	m.runtimeErr = ""
	m.prefsErr = ""
	m.proxyErr = ""
	m.prefsApplied = false
	m.state = StateStarting
	m.mu.Unlock()

	if m.opts.Proxy != nil {
		if err := m.opts.Proxy.Start(cfg.ListenAddr); err != nil {
			wrapped := fmt.Errorf("start proxy on %s: %w", cfg.ListenAddr, err)
			m.mu.Lock()
			m.proxyErr = wrapped.Error()
			m.state = StateFailed
			m.mu.Unlock()
			m.logf("runtime: %v", wrapped)
			return wrapped
		}
	}
	return nil
}

func (m *Manager) stopActiveLocked() {
	m.mu.RLock()
	backend := m.backend
	active := m.active
	m.mu.RUnlock()

	if m.opts.Proxy != nil {
		if err := m.opts.Proxy.Stop(); err != nil {
			m.logf("runtime: stop proxy: %v", err)
		}
	}
	if backend != nil && active {
		if err := backend.Close(); err != nil {
			m.logf("runtime: stop tsnet: %v", err)
		}
	}
	m.mu.Lock()
	m.backend = nil
	m.active = false
	m.backendState = ""
	m.prefsApplied = false
	m.proxyErr = ""
	m.mu.Unlock()
}

func (m *Manager) monitorLoop(ctx context.Context, gen uint64) {
	ticker := time.NewTicker(m.opts.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.reconcile(ctx, gen)
		}
	}
}

func (m *Manager) reconcile(ctx context.Context, gen uint64) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if !m.isGeneration(gen) {
		return
	}
	cfg := m.currentConfig()
	if cfg.InterfaceName == "" {
		return
	}
	info, err := m.validateAllowedInterface(cfg.InterfaceName)
	if err != nil {
		m.mu.Lock()
		if gen != m.generation {
			m.mu.Unlock()
			return
		}
		if m.interfaceInfo.Name == "" {
			m.interfaceInfo.Name = cfg.InterfaceName
		}
		m.interfaceOK = false
		m.interfaceErr = err.Error()
		wasActive := m.active
		if wasActive {
			m.waitingInterface = true
		}
		m.mu.Unlock()

		if wasActive {
			m.stopActiveLocked()
			m.mu.Lock()
			if gen == m.generation {
				m.runtimeErr = fmt.Sprintf("interface %q unavailable: %v", cfg.InterfaceName, err)
				m.state = StateFailed
				m.waitingInterface = true
				m.prefsApplied = false
			}
			m.mu.Unlock()
			m.logf("runtime: interface %q unavailable: %v", cfg.InterfaceName, err)
			return
		}
		m.mu.Lock()
		if gen == m.generation && m.waitingInterface {
			m.runtimeErr = fmt.Sprintf("interface %q unavailable: %v", cfg.InterfaceName, err)
			m.state = StateFailed
		}
		m.mu.Unlock()
		return
	}

	m.mu.Lock()
	if gen != m.generation {
		m.mu.Unlock()
		return
	}
	oldIndex := m.interfaceInfo.Index
	indexChanged := m.active && oldIndex != info.Index
	m.interfaceInfo = info
	m.interfaceOK = true
	m.interfaceErr = ""
	wasWaiting := m.waitingInterface
	m.waitingInterface = false
	active := m.active
	m.mu.Unlock()

	if indexChanged {
		m.stopActiveLocked()
		m.mu.Lock()
		if gen == m.generation {
			m.interfaceInfo = info
			m.interfaceOK = true
			m.interfaceErr = ""
			m.runtimeErr = ""
			m.state = StateStarting
			m.prefsApplied = false
		}
		m.mu.Unlock()
		m.logf("runtime: interface %q index changed from %d to %d; restarting", cfg.InterfaceName, oldIndex, info.Index)
		if err := m.startActiveLocked(ctx, cfg, info); err != nil {
			m.mu.Lock()
			if gen == m.generation {
				m.runtimeErr = err.Error()
				m.state = StateFailed
				if !m.active {
					m.waitingInterface = true
				}
			}
			m.mu.Unlock()
			return
		}
		m.reconcileActiveLocked(ctx, gen, cfg)
		return
	}

	if wasWaiting && !active {
		if err := m.startActiveLocked(ctx, cfg, info); err != nil {
			m.mu.Lock()
			if gen == m.generation {
				m.runtimeErr = err.Error()
				m.state = StateFailed
				if !m.active {
					m.waitingInterface = true
				}
			}
			m.mu.Unlock()
			return
		}
		m.logf("runtime: interface %q recovered", cfg.InterfaceName)
		active = true
	}
	if active {
		m.reconcileActiveLocked(ctx, gen, cfg)
	}
}

func (m *Manager) reconcileActiveLocked(ctx context.Context, gen uint64, cfg config.Config) {
	m.mu.RLock()
	if gen != m.generation || !m.active || m.backend == nil {
		m.mu.RUnlock()
		return
	}
	backend := m.backend
	m.mu.RUnlock()

	client, err := backend.LocalClient()
	if err != nil {
		m.setRuntimeStatusError(gen, fmt.Sprintf("open Tailscale client: %v", err))
		return
	}
	timeout := m.statusTimeout
	if timeout <= 0 {
		timeout = defaultStatusTimeout
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	status, err := client.Status(queryCtx)
	cancel()
	if err != nil {
		m.setRuntimeStatusError(gen, fmt.Sprintf("query Tailscale status: %v", err))
		return
	}

	m.mu.Lock()
	if gen != m.generation {
		m.mu.Unlock()
		return
	}
	m.runtimeErr = ""
	m.backendState = status.BackendState
	m.state = contractState(status.BackendState)
	needPrefs := status.BackendState == "Running" && (!m.prefsApplied || m.prefsErr != "")
	m.mu.Unlock()

	if status.BackendState != "Running" {
		m.mu.Lock()
		if gen == m.generation {
			m.prefsApplied = false
			m.prefsErr = ""
		}
		m.mu.Unlock()
		return
	}
	if !needPrefs {
		return
	}

	prefs, err := BuildPrefs(cfg, status)
	if err != nil {
		m.setPrefsError(gen, err)
		return
	}
	editCtx, editCancel := context.WithTimeout(ctx, timeout)
	_, err = client.EditPrefs(editCtx, prefs)
	editCancel()
	if err != nil {
		m.setPrefsError(gen, fmt.Errorf("apply Tailscale prefs: %w", err))
		return
	}
	m.mu.Lock()
	if gen == m.generation && m.active && m.backend == backend {
		m.prefsApplied = true
		m.prefsErr = ""
	}
	m.mu.Unlock()
}

func (m *Manager) setRuntimeStatusError(gen uint64, text string) {
	m.mu.Lock()
	changed := m.runtimeErr != text
	if gen == m.generation && m.active {
		m.runtimeErr = text
		m.state = StateFailed
	}
	m.mu.Unlock()
	if changed {
		m.logf("runtime: %s", text)
	}
}

func (m *Manager) setPrefsError(gen uint64, err error) {
	text := err.Error()
	m.mu.Lock()
	changed := m.prefsErr != text
	if gen == m.generation && m.active {
		m.prefsErr = text
	}
	m.mu.Unlock()
	if changed {
		m.logf("runtime: apply preferences: %s", text)
	}
}

func (m *Manager) Status(ctx context.Context) (*Status, error) {
	cfg := m.currentConfig()
	snap := m.snapshot()
	proxy := m.proxyStatus(cfg.ListenAddr)
	proxyErr := snap.proxyErr
	if proxy.Listening && proxy.Error == "" {
		proxyErr = ""
	}
	if proxy.Error == "" {
		proxy.Error = proxyErr
	} else if proxyErr != "" && !strings.Contains(proxy.Error, proxyErr) {
		proxy.Error = joinNonEmpty(proxy.Error, proxyErr)
	}
	result := &Status{
		Config:   cfg,
		Proxy:    proxy,
		ExitNode: cfg.ExitNode,
		Forwards: m.forwardStatuses(cfg),
		Interface: InterfaceStatus{
			Name:      snap.interfaceInfo.Name,
			Index:     snap.interfaceInfo.Index,
			Available: snap.interfaceOK,
			Error:     snap.interfaceErr,
		},
		DataDir:    m.opts.DataDir,
		ConfigPath: m.configPath(),
		Version:    config.Version,
		Addresses:  []string{},
		Health:     []string{},
		Routes:     []string{},
		Peers:      []Peer{},
	}
	if cfg.InterfaceName == "" {
		result.State = StateUnconfigured
		result.Interface = InterfaceStatus{}
		return result, nil
	}
	if result.Interface.Name == "" {
		result.Interface.Name = cfg.InterfaceName
	}
	result.State = snap.state
	if result.State == "" {
		result.State = StateStarting
	}

	if !snap.active || snap.backend == nil {
		result.Error = joinNonEmpty(snap.runtimeErr, snap.prefsErr, proxyErr, proxy.Error)
		if result.State != StateStopped && (snap.runtimeErr != "" || proxyErr != "" || proxy.Error != "") {
			result.State = StateFailed
		}
		return result, nil
	}
	result.BackendState = snap.backendState
	client, err := snap.backend.LocalClient()
	if err != nil {
		result.Error = joinNonEmpty(snap.runtimeErr, snap.prefsErr, proxyErr, proxy.Error, fmt.Sprintf("open Tailscale client: %v", err))
		result.State = StateFailed
		return result, nil
	}
	timeout := m.statusTimeout
	if timeout <= 0 {
		timeout = defaultStatusTimeout
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, err := client.Status(queryCtx)
	if err != nil {
		result.Error = joinNonEmpty(snap.runtimeErr, snap.prefsErr, proxyErr, proxy.Error, fmt.Sprintf("query Tailscale status: %v", err))
		result.State = StateFailed
		return result, nil
	}
	derpMap, _ := client.CurrentDERPMap(queryCtx)
	mapped := buildStatusFromLocal(cfg, status, derpMap)
	result.BackendState = mapped.BackendState
	result.AuthURL = mapped.AuthURL
	result.Hostname = mapped.Hostname
	result.Addresses = mapped.Addresses
	result.MagicDNSSuffix = mapped.MagicDNSSuffix
	result.Health = mapped.Health
	result.Routes = mapped.Routes
	result.Peers = mapped.Peers
	result.State = contractState(mapped.BackendState)
	if snap.runtimeErr != "" || proxyErr != "" || proxy.Error != "" {
		result.State = StateFailed
	}
	result.Online = result.State == StateRunning && mapped.BackendState == "Running"
	result.Error = joinNonEmpty(snap.runtimeErr, snap.prefsErr, proxyErr, proxy.Error)
	return result, nil
}

func (m *Manager) Login(ctx context.Context) error {
	client, err := m.activeClient()
	if err != nil {
		return err
	}
	opCtx, cancel := withDefaultTimeout(ctx, loginTimeout)
	defer cancel()
	if err := client.StartLoginInteractive(opCtx); err != nil {
		return fmt.Errorf("start interactive login: %w", err)
	}
	return nil
}

func (m *Manager) Logout(ctx context.Context) error {
	_, client, _, err := m.runningBackend(ctx)
	if err != nil {
		return err
	}
	opCtx, cancel := withDefaultTimeout(ctx, loginTimeout)
	defer cancel()
	if err := client.Logout(opCtx); err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	var hostnameErr error
	if cfg := m.currentConfig(); cfg.Hostname != "" {
		_, hostnameErr = client.EditPrefs(opCtx, &ipn.MaskedPrefs{
			HostnameSet: true,
			Prefs:       ipn.Prefs{Hostname: cfg.Hostname},
		})
	}
	if err := m.opts.Store.ClearAuthKey(); err != nil {
		return fmt.Errorf("logout: clear authKey: %w", err)
	}
	if hostnameErr != nil {
		return fmt.Errorf("logout: restore hostname: %w", hostnameErr)
	}
	return nil
}

func (m *Manager) Ping(ctx context.Context, address netip.Addr) (*PingResult, error) {
	if !address.IsValid() || address.Zone() != "" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidAddress, address.String())
	}
	_, client, _, err := m.runningBackend(ctx)
	if err != nil {
		return nil, err
	}
	opCtx, cancel := withDefaultTimeout(ctx, pingTimeout)
	defer cancel()
	result, err := client.Ping(opCtx, address, tailcfg.PingDisco)
	if err != nil {
		return nil, fmt.Errorf("ping %s: %w", address, err)
	}
	if result == nil {
		return nil, fmt.Errorf("ping %s returned no result", address)
	}
	if result.Err != "" {
		return nil, fmt.Errorf("ping %s: %s", address, result.Err)
	}
	relay := strings.TrimSpace(result.DERPRegionCode)
	name := ""
	if relay != "" {
		if derpMap, mapErr := client.CurrentDERPMap(opCtx); mapErr == nil {
			name = relayName(derpMap, relay)
		}
	}
	return &PingResult{
		LatencyMS: latencyMilliseconds(result.LatencySeconds),
		Direct:    result.Endpoint != "",
		PeerRelay: result.PeerRelay,
		Relay:     relay,
		RelayName: name,
	}, nil
}

func (m *Manager) Plan(ctx context.Context, network, addr string) (Plan, error) {
	backend, _, status, err := m.runningBackend(ctx)
	if err != nil {
		return Plan{}, err
	}
	resolved, viaTailscale, err := backend.Plan(ctx, network, addr)
	if err != nil {
		if fallbackAddr, ok := shortNameFallbackAddr(addr, status); ok {
			if retryResolved, retryVia, retryErr := backend.Plan(ctx, network, fallbackAddr); retryErr == nil {
				resolved, viaTailscale = retryResolved, retryVia
				err = nil
			} else {
				err = errors.Join(err, retryErr)
			}
		}
	}
	if err != nil {
		return Plan{}, fmt.Errorf("plan %s %s: %w", network, addr, err)
	}
	return Plan{AddrPort: resolved, ViaTailscale: viaTailscale}, nil
}

func (m *Manager) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	plan, err := m.Plan(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return m.DialResolved(ctx, network, plan.AddrPort)
}

func (m *Manager) DialResolved(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error) {
	if !addr.IsValid() || addr.Port() == 0 {
		return nil, fmt.Errorf("invalid dial target %s", addr)
	}
	snap := m.snapshot()
	if !snap.active || snap.backend == nil {
		return nil, ErrNotRunning
	}
	conn, err := snap.backend.Dial(ctx, network, addr.String())
	if err != nil {
		return nil, fmt.Errorf("dial %s %s: %w", network, addr, err)
	}
	return conn, nil
}

func (m *Manager) ApplyExitNode(ctx context.Context, value string) error {
	if err := config.ValidateExitNode(value); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidExitNode, err)
	}
	snap := m.snapshot()
	if !snap.active || snap.backend == nil {
		return nil
	}
	client, err := snap.backend.LocalClient()
	if err != nil {
		return fmt.Errorf("open Tailscale client: %w", err)
	}
	timeout := m.statusTimeout
	if timeout <= 0 {
		timeout = defaultStatusTimeout
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	status, err := client.Status(queryCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("query Tailscale status: %w", err)
	}
	if status.BackendState != "Running" {
		return nil
	}
	cfg := m.currentConfig()
	cfg.ExitNode = value
	prefs, err := BuildPrefs(cfg, status)
	if err != nil {
		return err
	}
	editCtx, editCancel := context.WithTimeout(ctx, timeout)
	_, err = client.EditPrefs(editCtx, prefs)
	editCancel()
	if err != nil {
		return fmt.Errorf("apply exit node: %w", err)
	}
	m.mu.Lock()
	if m.active && m.backend == snap.backend {
		m.prefsApplied = true
		m.prefsErr = ""
	}
	m.mu.Unlock()
	return nil
}

func (m *Manager) SetExitNode(ctx context.Context, value string) error {
	return m.ApplyExitNode(ctx, value)
}

func (m *Manager) activeClient() (LocalClient, error) {
	snap := m.snapshot()
	if !snap.active || snap.backend == nil {
		return nil, ErrNotRunning
	}
	client, err := snap.backend.LocalClient()
	if err != nil {
		return nil, fmt.Errorf("open Tailscale client: %w", err)
	}
	return client, nil
}

func (m *Manager) runningBackend(ctx context.Context) (Backend, LocalClient, *ipnstate.Status, error) {
	snap := m.snapshot()
	if !snap.active || snap.backend == nil {
		return nil, nil, nil, ErrNotRunning
	}
	client, err := snap.backend.LocalClient()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open Tailscale client: %w", err)
	}
	timeout := m.statusTimeout
	if timeout <= 0 {
		timeout = defaultStatusTimeout
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	status, err := client.Status(queryCtx)
	cancel()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("query Tailscale status: %w", err)
	}
	if status.BackendState != "Running" {
		return nil, nil, nil, fmt.Errorf("%w: backend state %s", ErrNotRunning, status.BackendState)
	}
	return snap.backend, client, status, nil
}

func shortNameFallbackAddr(addr string, status *ipnstate.Status) (string, bool) {
	if status == nil {
		return "", false
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || strings.Contains(host, ".") || strings.Contains(host, ":") {
		return "", false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return "", false
	}
	suffix := strings.TrimSpace(status.MagicDNSSuffix)
	if suffix == "" && status.CurrentTailnet != nil {
		suffix = strings.TrimSpace(status.CurrentTailnet.MagicDNSSuffix)
	}
	suffix = strings.Trim(suffix, ".")
	if suffix == "" {
		return "", false
	}
	return net.JoinHostPort(host+"."+suffix, port), true
}

func (m *Manager) snapshot() snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return snapshot{
		backend:          m.backend,
		active:           m.active,
		generation:       m.generation,
		state:            m.state,
		backendState:     m.backendState,
		runtimeErr:       m.runtimeErr,
		prefsErr:         m.prefsErr,
		proxyErr:         m.proxyErr,
		interfaceInfo:    m.interfaceInfo,
		interfaceOK:      m.interfaceOK,
		interfaceErr:     m.interfaceErr,
		waitingInterface: m.waitingInterface,
		prefsApplied:     m.prefsApplied,
	}
}

func (m *Manager) isGeneration(gen uint64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return gen == m.generation
}

func (m *Manager) currentConfig() config.Config {
	if m.opts.Store == nil {
		return config.Default()
	}
	return m.opts.Store.Current()
}

func (m *Manager) validateAllowedInterface(name string) (bind.InterfaceInfo, error) {
	info, err := m.opts.ValidateInterface(name)
	if err != nil {
		return bind.InterfaceInfo{}, err
	}
	if info.Name != name {
		return bind.InterfaceInfo{}, fmt.Errorf("interface %q does not match selected interface %q", info.Name, name)
	}
	if info.Index <= 0 || !info.Up || info.Loopback {
		return bind.InterfaceInfo{}, fmt.Errorf("interface %q is not an eligible allowlisted interface", name)
	}
	return info, nil
}

func (m *Manager) configPath() string {
	if m.opts.Store == nil {
		return ""
	}
	return m.opts.Store.Path()
}

func (m *Manager) proxyStatus(address string) ProxyStatus {
	result := ProxyStatus{Address: address, Protocols: config.ProxyProtocols()}
	if m.opts.Proxy != nil {
		result = m.opts.Proxy.Status(address)
	}
	if result.Address == "" {
		result.Address = address
	}
	if len(result.Protocols) == 0 {
		result.Protocols = config.ProxyProtocols()
	}
	return result
}

func (m *Manager) forwardStatuses(cfg config.Config) []ForwardStatus {
	fallback := baseForwardStatuses(cfg.Forwards)
	provider, ok := m.opts.Proxy.(ForwardStatusProvider)
	if !ok {
		return fallback
	}
	provided := provider.ForwardsStatus()
	byListen := make(map[string]ForwardStatus, len(provided))
	for _, status := range provided {
		byListen[status.Listen] = status
	}
	result := make([]ForwardStatus, 0, len(cfg.Forwards))
	for i, rule := range cfg.Forwards {
		if status, exists := byListen[rule.Listen]; exists {
			status.Listen = rule.Listen
			status.Target = rule.Target
			result = append(result, status)
		} else {
			result = append(result, fallback[i])
		}
	}
	return result
}

func (m *Manager) logf(format string, args ...any) {
	if m.opts.Logger != nil {
		m.opts.Logger.Printf(format, args...)
	}
}

func withDefaultTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}
