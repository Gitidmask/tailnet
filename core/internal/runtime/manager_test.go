package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"
	"github.com/metacubex/tailscale/types/key"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
)

type fakeLocalClient struct {
	mu            sync.Mutex
	status        *ipnstate.Status
	statusErr     error
	blockStatus   bool
	statusEntered chan struct{}
	derpMap       *tailcfg.DERPMap
	edits         []*ipn.MaskedPrefs
	editErr       error
	loginCalls    int
	loginErr      error
	logoutCalls   int
	logoutErr     error
	pingCalls     int
	pingAddrs     []netip.Addr
	pingTypes     []tailcfg.PingType
	pingResult    *ipnstate.PingResult
	pingErr       error
}

func (f *fakeLocalClient) Status(ctx context.Context) (*ipnstate.Status, error) {
	f.mu.Lock()
	block := f.blockStatus
	entered := f.statusEntered
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statusErr != nil {
		return nil, f.statusErr
	}
	if f.status == nil {
		return nil, errors.New("no fake status configured")
	}
	copied := *f.status
	return &copied, nil
}

func (f *fakeLocalClient) CurrentDERPMap(context.Context) (*tailcfg.DERPMap, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.derpMap, nil
}

func (f *fakeLocalClient) EditPrefs(_ context.Context, mp *ipn.MaskedPrefs) (*ipn.Prefs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := *mp
	f.edits = append(f.edits, &copied)
	if f.editErr != nil {
		return nil, f.editErr
	}
	return &ipn.Prefs{}, nil
}

func (f *fakeLocalClient) StartLoginInteractive(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loginCalls++
	return f.loginErr
}

func (f *fakeLocalClient) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logoutCalls++
	return f.logoutErr
}

func (f *fakeLocalClient) Ping(_ context.Context, addr netip.Addr, pingType tailcfg.PingType) (*ipnstate.PingResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pingCalls++
	f.pingAddrs = append(f.pingAddrs, addr)
	f.pingTypes = append(f.pingTypes, pingType)
	if f.pingErr != nil {
		return nil, f.pingErr
	}
	return f.pingResult, nil
}

func (f *fakeLocalClient) setStatus(status *ipnstate.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *fakeLocalClient) setBlockStatus(block bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blockStatus = block
}

func (f *fakeLocalClient) editCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.edits)
}

func (f *fakeLocalClient) lastEdit() *ipn.MaskedPrefs {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.edits) == 0 {
		return nil
	}
	return f.edits[len(f.edits)-1]
}

type fakeBackend struct {
	mu           sync.Mutex
	local        LocalClient
	startErr     error
	planAddr     netip.AddrPort
	planVia      bool
	planErr      error
	planFn       func(ctx context.Context, network, addr string) (netip.AddrPort, bool, error)
	dialConn     net.Conn
	dialErr      error
	startCalls   atomic.Int32
	closeCalls   atomic.Int32
	inStart      atomic.Bool
	overlap      atomic.Bool
	startEntered chan struct{}
	startGate    <-chan struct{}
	planCalls    []string
	dialCalls    []string
	events       *eventLog
}

func (f *fakeBackend) Start() error {
	f.startCalls.Add(1)
	f.inStart.Store(true)
	if f.events != nil {
		f.events.add("backend.start")
	}
	if f.startEntered != nil {
		select {
		case f.startEntered <- struct{}{}:
		default:
		}
	}
	if f.startGate != nil {
		<-f.startGate
	}
	f.inStart.Store(false)
	if f.startErr != nil {
		return f.startErr
	}
	return nil
}

func (f *fakeBackend) Close() error {
	if f.inStart.Load() {
		f.overlap.Store(true)
	}
	f.closeCalls.Add(1)
	if f.events != nil {
		f.events.add("backend.close")
	}
	return nil
}

func (f *fakeBackend) LocalClient() (LocalClient, error) {
	if f.local == nil {
		return nil, errors.New("no fake local client")
	}
	return f.local, nil
}

func (f *fakeBackend) Plan(ctx context.Context, network, addr string) (netip.AddrPort, bool, error) {
	f.mu.Lock()
	f.planCalls = append(f.planCalls, network+" "+addr)
	planFn := f.planFn
	f.mu.Unlock()
	if planFn != nil {
		return planFn(ctx, network, addr)
	}
	return f.planAddr, f.planVia, f.planErr
}

func (f *fakeBackend) Dial(_ context.Context, network, addr string) (net.Conn, error) {
	f.mu.Lock()
	f.dialCalls = append(f.dialCalls, network+" "+addr)
	f.mu.Unlock()
	if f.dialErr != nil {
		return nil, f.dialErr
	}
	return f.dialConn, nil
}

func (f *fakeBackend) planRecord() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.planCalls...)
}

func (f *fakeBackend) dialRecord() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.dialCalls...)
}

type fakeProxy struct {
	mu         sync.Mutex
	listening  bool
	address    string
	startErr   error
	stopErr    error
	errText    string
	startCalls int
	stopCalls  int
	events     *eventLog
}

func (f *fakeProxy) Start(address string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls++
	f.address = address
	if f.events != nil {
		f.events.add("proxy.start")
	}
	if f.startErr != nil {
		f.listening = false
		f.errText = f.startErr.Error()
		return f.startErr
	}
	f.listening = true
	f.errText = ""
	return nil
}

func (f *fakeProxy) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
	f.listening = false
	if f.events != nil {
		f.events.add("proxy.stop")
	}
	return f.stopErr
}

func (f *fakeProxy) Status(address string) ProxyStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	displayAddress := f.address
	if displayAddress == "" {
		displayAddress = address
	}
	return ProxyStatus{
		Listening: f.listening,
		Address:   displayAddress,
		Error:     f.errText,
	}
}

func (f *fakeProxy) counts() (starts, stops int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.startCalls, f.stopCalls
}

type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) add(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *eventLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

func runningStatus() *ipnstate.Status {
	return &ipnstate.Status{
		BackendState:   "Running",
		AuthURL:        "https://login.example/auth",
		MagicDNSSuffix: "tail.example.ts.net",
		TailscaleIPs: []netip.Addr{
			netip.MustParseAddr("100.64.0.1"),
			netip.MustParseAddr("fd7a:115c:a1e0::1"),
		},
		Health: []string{"healthy"},
		Self:   &ipnstate.PeerStatus{HostName: "live-host"},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			testNodeKey(): {
				HostName:       "peer-one",
				DNSName:        "peer-one.tail.example.ts.net.",
				OS:             "linux",
				Online:         true,
				Active:         true,
				Relay:          "lax",
				CurAddr:        "198.51.100.9:41641",
				TailscaleIPs:   []netip.Addr{netip.MustParseAddr("100.64.0.2")},
				PrimaryRoutes:  routesView(netip.MustParsePrefix("10.88.0.1/24")),
				ExitNodeOption: true,
			},
		},
	}
}

func validIface() bind.InterfaceInfo {
	return bind.InterfaceInfo{
		Name:      "Ethernet",
		Index:     12,
		Addresses: []string{"192.168.1.20/24"},
		Up:        true,
	}
}

func testManager(t *testing.T, cfg config.Config, local *fakeLocalClient, proxy *fakeProxy, validate func(string) (bind.InterfaceInfo, error), factory BackendFactory, poll time.Duration) (*Manager, *config.Store) {
	t.Helper()
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "config.json")
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	store := config.NewStore(path, cfg)
	if proxy == nil {
		proxy = &fakeProxy{}
	}
	if validate == nil {
		validate = func(string) (bind.InterfaceInfo, error) { return validIface(), nil }
	}
	if factory == nil {
		factory = func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
			return &fakeBackend{local: local}
		}
	}
	if poll <= 0 {
		poll = 20 * time.Millisecond
	}
	return NewManager(Options{
		Store:             store,
		DataDir:           dataDir,
		Proxy:             proxy,
		Logger:            log.New(io.Discard, "", 0),
		ValidateInterface: validate,
		NewBackend:        factory,
		PollInterval:      poll,
		StatusTimeout:     300 * time.Millisecond,
	}), store
}

func TestManagerUnconfigured(t *testing.T) {
	cfg := config.Default()
	local := &fakeLocalClient{status: runningStatus()}
	var validateCalls atomic.Int32
	var factoryCalls atomic.Int32
	m, store := testManager(t, cfg, local, nil, func(string) (bind.InterfaceInfo, error) {
		validateCalls.Add(1)
		return validIface(), nil
	}, func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		factoryCalls.Add(1)
		return &fakeBackend{local: local}
	}, 0)

	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start(unconfigured) = %v", err)
	}
	status, err := m.Status(ctx)
	if err != nil {
		t.Fatalf("Status(unconfigured) = %v", err)
	}
	if status.State != StateUnconfigured {
		t.Fatalf("State = %q, want unconfigured", status.State)
	}
	if status.BackendState != "" || status.Online {
		t.Fatalf("unconfigured backend/online = %q/%v", status.BackendState, status.Online)
	}
	if status.Proxy.Listening || status.Proxy.Address != cfg.ListenAddr || status.Proxy.Error != "" {
		t.Fatalf("unconfigured Proxy = %+v", status.Proxy)
	}
	if status.Interface.Name != "" || status.Interface.Available || status.Interface.Index != 0 {
		t.Fatalf("unconfigured Interface = %+v", status.Interface)
	}
	if !reflect.DeepEqual(status.Config, cfg) || status.DataDir == "" || status.ConfigPath != store.Path() || status.Version != config.Version {
		t.Fatalf("unconfigured metadata = %+v", status)
	}
	if status.Addresses == nil || status.Health == nil || status.Routes == nil || status.Peers == nil {
		t.Fatalf("unconfigured slices must be non-nil: %+v", status)
	}
	if validateCalls.Load() != 0 || factoryCalls.Load() != 0 {
		t.Fatalf("unconfigured called validate/factory = %d/%d", validateCalls.Load(), factoryCalls.Load())
	}

	if _, err := m.Plan(ctx, "tcp", "example.com:80"); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Plan(unconfigured) = %v, want ErrNotRunning", err)
	}
	if err := m.Login(ctx); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Login(unconfigured) = %v, want ErrNotRunning", err)
	}
	if err := m.Logout(ctx); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Logout(unconfigured) = %v, want ErrNotRunning", err)
	}
	if _, err := m.Ping(ctx, netip.MustParseAddr("100.64.0.2")); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Ping(unconfigured) = %v, want ErrNotRunning", err)
	}
	if err := m.ApplyExitNode(ctx, "peer-one"); err != nil {
		t.Fatalf("ApplyExitNode(unconfigured) = %v, want nil", err)
	}
}

func TestManagerStartStatusPrefsLoginPingLogoutStop(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.Hostname = "config-host"
	cfg.AuthKey = "tskey-secret"
	cfg.ExitNodeAllowLANAccess = true

	local := &fakeLocalClient{
		status: runningStatus(),
		derpMap: &tailcfg.DERPMap{Regions: map[int]*tailcfg.DERPRegion{
			1: {RegionID: 1, RegionCode: "lax", RegionName: "Los Angeles"},
		}},
		pingResult: &ipnstate.PingResult{
			LatencySeconds: 0.0124,
			Endpoint:       "198.51.100.2:41641",
			PeerRelay:      "203.0.113.2:40000:vni:1",
			DERPRegionCode: "lax",
		},
	}
	proxy := &fakeProxy{}
	var backends []*fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend := &fakeBackend{local: local}
		backends = append(backends, backend)
		return backend
	}
	m, store := testManager(t, cfg, local, proxy, nil, factory, 0)
	ctx := context.Background()

	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	if len(backends) != 1 {
		t.Fatalf("created %d backends, want 1", len(backends))
	}
	if backends[0].startCalls.Load() != 1 {
		t.Fatalf("backend Start calls = %d, want 1", backends[0].startCalls.Load())
	}
	starts, _ := proxy.counts()
	if starts != 1 {
		t.Fatalf("proxy Start calls = %d, want 1", starts)
	}
	if proxy.Status(cfg.ListenAddr).Address != cfg.ListenAddr || !proxy.Status(cfg.ListenAddr).Listening {
		t.Fatalf("proxy status after Start = %+v", proxy.Status(cfg.ListenAddr))
	}
	if local.editCount() != 1 {
		t.Fatalf("EditPrefs calls after Start = %d, want 1", local.editCount())
	}
	firstEdit := local.lastEdit()
	if !firstEdit.RouteAllSet || !firstEdit.ExitNodeAllowLANAccessSet || !firstEdit.ExitNodeIPSet {
		t.Fatalf("startup prefs missing masks: %+v", firstEdit)
	}
	if !firstEdit.ExitNodeIDSet || firstEdit.ExitNodeID != "" || firstEdit.ExitNodeIP.IsValid() {
		t.Fatalf("startup prefs did not explicitly clear exit node: %+v", firstEdit)
	}

	status, err := m.Status(ctx)
	if err != nil {
		t.Fatalf("Status() = %v", err)
	}
	if status.State != StateRunning || status.BackendState != "Running" || !status.Online {
		t.Fatalf("running status = state %q backend %q online %v", status.State, status.BackendState, status.Online)
	}
	if status.AuthURL != local.status.AuthURL || status.Hostname != "live-host" {
		t.Fatalf("status auth/hostname = %q/%q", status.AuthURL, status.Hostname)
	}
	if len(status.Addresses) != 2 || status.MagicDNSSuffix != "tail.example.ts.net" {
		t.Fatalf("status addresses/magic = %v/%q", status.Addresses, status.MagicDNSSuffix)
	}
	if len(status.Health) != 1 || len(status.Routes) != 1 || len(status.Peers) != 1 {
		t.Fatalf("status health/routes/peers = %v/%v/%v", status.Health, status.Routes, status.Peers)
	}
	if status.Peers[0].RelayName != "Los Angeles" || status.Peers[0].Hostname != "peer-one" {
		t.Fatalf("peer mapping = %+v", status.Peers[0])
	}
	if status.Proxy.Listening != true || status.Proxy.Address != cfg.ListenAddr {
		t.Fatalf("status proxy = %+v", status.Proxy)
	}
	if !status.Interface.Available || status.Interface.Name != "Ethernet" || status.Interface.Index != 12 {
		t.Fatalf("status interface = %+v", status.Interface)
	}
	if !reflect.DeepEqual(status.Config, cfg) || status.DataDir == "" || status.ConfigPath != store.Path() || status.Version != config.Version {
		t.Fatalf("status metadata mismatch: %+v", status)
	}

	if err := m.Login(ctx); err != nil {
		t.Fatalf("Login() = %v", err)
	}
	if local.loginCalls != 1 {
		t.Fatalf("loginCalls = %d, want 1", local.loginCalls)
	}

	ping, err := m.Ping(ctx, netip.MustParseAddr("100.64.0.2"))
	if err != nil {
		t.Fatalf("Ping() = %v", err)
	}
	if ping.LatencyMS != 12 || !ping.Direct || ping.Relay != "lax" || ping.RelayName != "Los Angeles" {
		t.Fatalf("Ping() = %+v", ping)
	}
	if ping.PeerRelay != "203.0.113.2:40000:vni:1" {
		t.Fatalf("Ping() peerRelay = %q", ping.PeerRelay)
	}
	if local.pingCalls != 1 || local.pingAddrs[0] != netip.MustParseAddr("100.64.0.2") || local.pingTypes[0] != tailcfg.PingDisco {
		t.Fatalf("ping calls = %d %v %v", local.pingCalls, local.pingAddrs, local.pingTypes)
	}

	if err := m.Logout(ctx); err != nil {
		t.Fatalf("Logout() = %v", err)
	}
	if local.logoutCalls != 1 {
		t.Fatalf("logoutCalls = %d, want 1", local.logoutCalls)
	}
	if store.Current().AuthKey != "" {
		t.Fatalf("in-memory authKey after logout = %q", store.Current().AuthKey)
	}
	onDisk, err := config.Load(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.AuthKey != "" {
		t.Fatalf("disk authKey after logout = %q", onDisk.AuthKey)
	}

	if err := m.Stop(ctx); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	if backends[0].closeCalls.Load() != 1 {
		t.Fatalf("backend Close calls = %d, want 1", backends[0].closeCalls.Load())
	}
	_, stops := proxy.counts()
	if stops < 1 {
		t.Fatalf("proxy Stop calls = %d, want >= 1", stops)
	}
	status, err = m.Status(ctx)
	if err != nil {
		t.Fatalf("Status(stopped) = %v", err)
	}
	if status.State != StateStopped || status.BackendState != "" || status.Online {
		t.Fatalf("stopped status = %+v", status)
	}
	if status.Proxy.Listening || status.Proxy.Address != cfg.ListenAddr {
		t.Fatalf("stopped proxy = %+v", status.Proxy)
	}
}

func TestManagerLogoutRestoresConfiguredHostname(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	cfg.Hostname = "config-host"
	cfg.AuthKey = "tskey-secret"

	local := &fakeLocalClient{status: runningStatus()}
	m, store := testManager(t, cfg, local, nil, nil, nil, 0)
	ctx := context.Background()

	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	editsAfterStart := local.editCount()
	if err := m.Logout(ctx); err != nil {
		t.Fatalf("Logout() = %v", err)
	}
	if local.editCount() != editsAfterStart+1 {
		t.Fatalf("EditPrefs calls after Logout = %d, want %d", local.editCount(), editsAfterStart+1)
	}
	lastEdit := local.lastEdit()
	if !lastEdit.HostnameSet || lastEdit.Hostname != cfg.Hostname {
		t.Fatalf("logout hostname edit = %+v, want HostnameSet=true Hostname=%q", lastEdit, cfg.Hostname)
	}
	if store.Current().AuthKey != "" {
		t.Fatalf("in-memory authKey after logout = %q, want empty", store.Current().AuthKey)
	}
}

func TestManagerLogoutHostnameEdgeCases(t *testing.T) {
	t.Run("empty hostname skips restore edit", func(t *testing.T) {
		cfg := config.Default()
		cfg.InterfaceName = "Ethernet"
		cfg.AuthKey = "tskey-secret"

		local := &fakeLocalClient{status: runningStatus()}
		m, store := testManager(t, cfg, local, nil, nil, nil, 0)
		ctx := context.Background()

		if err := m.Start(ctx); err != nil {
			t.Fatalf("Start() = %v", err)
		}
		editsAfterStart := local.editCount()
		if err := m.Logout(ctx); err != nil {
			t.Fatalf("Logout() = %v", err)
		}
		if local.editCount() != editsAfterStart {
			t.Fatalf("EditPrefs calls after Logout = %d, want %d", local.editCount(), editsAfterStart)
		}
		if store.Current().AuthKey != "" {
			t.Fatalf("in-memory authKey after logout = %q, want empty", store.Current().AuthKey)
		}
	})

	t.Run("hostname edit failure still clears auth key", func(t *testing.T) {
		cfg := config.Default()
		cfg.InterfaceName = "Ethernet"
		cfg.Hostname = "config-host"
		cfg.AuthKey = "tskey-secret"

		local := &fakeLocalClient{status: runningStatus()}
		m, store := testManager(t, cfg, local, nil, nil, nil, 0)
		ctx := context.Background()

		if err := m.Start(ctx); err != nil {
			t.Fatalf("Start() = %v", err)
		}
		local.mu.Lock()
		local.editErr = errors.New("edit denied")
		local.mu.Unlock()

		err := m.Logout(ctx)
		if err == nil || !strings.Contains(err.Error(), "restore hostname") {
			t.Fatalf("Logout() error = %v, want hostname restore failure", err)
		}
		if store.Current().AuthKey != "" {
			t.Fatalf("in-memory authKey after logout = %q, want empty", store.Current().AuthKey)
		}
		onDisk, loadErr := config.Load(store.Path())
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		if onDisk.AuthKey != "" {
			t.Fatalf("disk authKey after logout = %q, want empty", onDisk.AuthKey)
		}
	})
}

func TestManagerNeedsLoginAndApprovalStates(t *testing.T) {
	for _, test := range []struct {
		backendState string
		wantState    string
	}{
		{backendState: "NeedsLogin", wantState: StateNeedsLogin},
		{backendState: "NeedsMachineAuth", wantState: StateNeedsApproval},
		{backendState: "Stopped", wantState: StateStopped},
	} {
		t.Run(test.backendState, func(t *testing.T) {
			cfg := config.Default()
			cfg.InterfaceName = "Ethernet"
			status := runningStatus()
			status.BackendState = test.backendState
			local := &fakeLocalClient{status: status}
			m, _ := testManager(t, cfg, local, nil, nil, nil, 0)
			ctx := context.Background()
			if err := m.Start(ctx); err != nil {
				t.Fatalf("Start() = %v", err)
			}
			got, err := m.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got.State != test.wantState {
				t.Fatalf("State = %q, want %q", got.State, test.wantState)
			}
			if got.Online {
				t.Fatal("Online = true for non-running backend")
			}
			if test.backendState == "NeedsLogin" {
				if err := m.Login(ctx); err != nil {
					t.Fatalf("Login(needs_login) = %v, want allowed", err)
				}
				if err := m.Logout(ctx); !errors.Is(err, ErrNotRunning) {
					t.Fatalf("Logout(needs_login) = %v, want ErrNotRunning", err)
				}
			}
			if _, err := m.Plan(ctx, "tcp", "example.com:80"); !errors.Is(err, ErrNotRunning) {
				t.Fatalf("Plan(%s) = %v, want ErrNotRunning", test.backendState, err)
			}
			_ = m.Stop(ctx)
		})
	}
}

func TestManagerPlanAndDialUseResolvedAddress(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	clientSide, serverSide := net.Pipe()
	defer serverSide.Close()
	resolved := netip.MustParseAddrPort("203.0.113.10:80")
	var backend *fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend = &fakeBackend{
			local:    local,
			planAddr: resolved,
			planVia:  true,
			dialConn: clientSide,
		}
		return backend
	}
	m, _ := testManager(t, cfg, local, nil, nil, factory, 0)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}

	plan, err := m.Plan(ctx, "tcp", "example.test:80")
	if err != nil {
		t.Fatalf("Plan() = %v", err)
	}
	if plan.AddrPort != resolved || !plan.ViaTailscale {
		t.Fatalf("Plan() = %+v", plan)
	}
	if got := backend.planRecord(); len(got) != 1 || got[0] != "tcp example.test:80" {
		t.Fatalf("backend Plan calls = %v", got)
	}

	conn, err := m.Dial(ctx, "tcp", "example.test:443")
	if err != nil {
		t.Fatalf("Dial() = %v", err)
	}
	if conn == nil {
		t.Fatal("Dial() returned nil conn")
	}
	_ = conn.Close()
	if got := backend.planRecord(); len(got) != 2 || got[1] != "tcp example.test:443" {
		t.Fatalf("backend Plan calls after Dial = %v", got)
	}
	if got := backend.dialRecord(); len(got) != 1 || got[0] != "tcp 203.0.113.10:80" {
		t.Fatalf("backend Dial calls = %v, want resolved IP:port", got)
	}

	if _, err := m.DialResolved(ctx, "tcp", resolved); err != nil {
		t.Fatalf("DialResolved() = %v", err)
	}

	local.setStatus(&ipnstate.Status{BackendState: "Starting"})
	if _, err := m.Plan(ctx, "tcp", "example.test:80"); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Plan(starting) = %v, want ErrNotRunning", err)
	}
}

func TestManagerPlanShortNameFallback(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	resolved := netip.MustParseAddrPort("100.64.0.2:80")
	var backend *fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend = &fakeBackend{
			local: local,
			planFn: func(_ context.Context, _ string, addr string) (netip.AddrPort, bool, error) {
				switch addr {
				case "short:80":
					return netip.AddrPort{}, false, errors.New("Tailscale Service short name not found")
				case "short.tail.example.ts.net:80":
					return resolved, true, nil
				default:
					return netip.AddrPort{}, false, fmt.Errorf("unexpected plan address %q", addr)
				}
			},
		}
		return backend
	}
	m, _ := testManager(t, cfg, local, nil, nil, factory, 0)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	plan, err := m.Plan(ctx, "tcp", "short:80")
	if err != nil {
		t.Fatalf("Plan(short fallback) = %v", err)
	}
	if plan.AddrPort != resolved || !plan.ViaTailscale {
		t.Fatalf("Plan(short fallback) = %+v", plan)
	}
	wantCalls := []string{"tcp short:80", "tcp short.tail.example.ts.net:80"}
	if got := backend.planRecord(); !reflect.DeepEqual(got, wantCalls) {
		t.Fatalf("plan calls = %v, want %v", got, wantCalls)
	}

	if _, err := m.Plan(ctx, "tcp", "short.local:80"); err == nil {
		t.Fatal("Plan(dotted host failure) = nil, want error without fallback")
	}
	if got := backend.planRecord(); len(got) != 3 || got[2] != "tcp short.local:80" {
		t.Fatalf("dotted host plan calls = %v, want one additional attempt", got)
	}

	noSuffix := runningStatus()
	noSuffix.MagicDNSSuffix = ""
	noSuffix.CurrentTailnet = nil
	local.setStatus(noSuffix)
	if _, err := m.Plan(ctx, "tcp", "short:80"); err == nil {
		t.Fatal("Plan(short without MagicDNS suffix) = nil, want error")
	}
	if got := backend.planRecord(); len(got) != 4 || got[3] != "tcp short:80" {
		t.Fatalf("no-suffix plan calls = %v", got)
	}
}

func TestManagerPingErrors(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	m, _ := testManager(t, cfg, local, nil, nil, nil, 0)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Ping(ctx, netip.Addr{}); !errors.Is(err, ErrInvalidAddress) {
		t.Fatalf("Ping(invalid) = %v, want ErrInvalidAddress", err)
	}
	if local.pingCalls != 0 {
		t.Fatalf("Ping(invalid) called LocalClient.Ping %d times", local.pingCalls)
	}

	local.mu.Lock()
	local.pingResult = &ipnstate.PingResult{Err: "peer unreachable"}
	local.mu.Unlock()
	if _, err := m.Ping(ctx, netip.MustParseAddr("100.64.0.2")); err == nil || !strings.Contains(err.Error(), "peer unreachable") {
		t.Fatalf("Ping(result.Err) = %v, want peer unreachable", err)
	}

	local.mu.Lock()
	local.pingResult = nil
	local.pingErr = errors.New("ping transport failed")
	local.mu.Unlock()
	if _, err := m.Ping(ctx, netip.MustParseAddr("100.64.0.2")); err == nil || !strings.Contains(err.Error(), "ping transport failed") {
		t.Fatalf("Ping(transport error) = %v", err)
	}

	local.mu.Lock()
	local.pingErr = nil
	local.mu.Unlock()
	if _, err := m.Ping(ctx, netip.MustParseAddr("100.64.0.2")); err == nil {
		t.Fatal("Ping(nil result) = nil, want error")
	}
}

func TestManagerInterfaceLossFailsClosedAndRecovers(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	events := &eventLog{}
	proxy := &fakeProxy{events: events}
	var available atomic.Bool
	available.Store(true)
	validate := func(string) (bind.InterfaceInfo, error) {
		if !available.Load() {
			return bind.InterfaceInfo{Name: "Ethernet"}, errors.New("interface Ethernet is down")
		}
		return validIface(), nil
	}
	var backendsMu sync.Mutex
	var backends []*fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend := &fakeBackend{local: local, events: events}
		backendsMu.Lock()
		backends = append(backends, backend)
		backendsMu.Unlock()
		return backend
	}
	m, _ := testManager(t, cfg, local, proxy, validate, factory, 15*time.Millisecond)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	initial, err := m.Status(ctx)
	if err != nil || initial.State != StateRunning {
		t.Fatalf("initial Status() = %+v, %v", initial, err)
	}

	available.Store(false)
	waitFor(t, 2*time.Second, func() bool {
		status, err := m.Status(ctx)
		return err == nil && status.State == StateFailed &&
			!status.Proxy.Listening && !status.Interface.Available &&
			status.Error != "" && strings.Contains(status.Error, "interface")
	})
	backendsMu.Lock()
	if len(backends) != 1 {
		backendsMu.Unlock()
		t.Fatalf("backends after loss = %d, want 1", len(backends))
	}
	first := backends[0]
	backendsMu.Unlock()
	if first.closeCalls.Load() != 1 {
		t.Fatalf("first backend Close calls = %d, want 1", first.closeCalls.Load())
	}
	if _, stops := proxy.counts(); stops < 1 {
		t.Fatalf("proxy Stop calls = %d, want >= 1", stops)
	}
	assertEventOrder(t, events.snapshot(), "proxy.stop", "backend.close")

	available.Store(true)
	waitFor(t, 2*time.Second, func() bool {
		status, err := m.Status(ctx)
		return err == nil && status.State == StateRunning && status.Online &&
			status.Proxy.Listening && status.Interface.Available && status.Error == ""
	})
	backendsMu.Lock()
	backendCount := len(backends)
	second := backends[len(backends)-1]
	backendsMu.Unlock()
	if backendCount != 2 {
		t.Fatalf("backends after recovery = %d, want 2", backendCount)
	}
	if second.startCalls.Load() != 1 {
		t.Fatalf("recovered backend Start calls = %d, want 1", second.startCalls.Load())
	}
	if starts, _ := proxy.counts(); starts < 2 {
		t.Fatalf("proxy Start calls after recovery = %d, want >= 2", starts)
	}
	eventsNow := events.snapshot()
	assertEventOrder(t, eventsNow[len(eventsNow)/2:], "backend.start", "proxy.start")

	if err := m.Stop(ctx); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
}

func TestManagerRejectsInterfaceNameMismatch(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "WLAN"
	local := &fakeLocalClient{status: runningStatus()}
	var factoryCalls atomic.Int32
	validate := func(string) (bind.InterfaceInfo, error) {
		return validIface(), nil
	}
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		factoryCalls.Add(1)
		return &fakeBackend{local: local}
	}
	proxy := &fakeProxy{}
	m, _ := testManager(t, cfg, local, proxy, validate, factory, 0)
	ctx := context.Background()

	if err := m.Start(ctx); err == nil {
		t.Fatal("Start() = nil, want allowlist mismatch error")
	}
	if factoryCalls.Load() != 0 {
		t.Fatalf("backend factory calls = %d, want 0", factoryCalls.Load())
	}
	if starts, _ := proxy.counts(); starts != 0 {
		t.Fatalf("proxy Start calls = %d, want 0", starts)
	}
	status, err := m.Status(ctx)
	if err != nil {
		t.Fatalf("Status() = %v", err)
	}
	if status.State != StateFailed || !strings.Contains(status.Error, "WLAN") || !strings.Contains(status.Error, "Ethernet") {
		t.Fatalf("status = %+v, want failed allowlist mismatch", status)
	}
}

func TestManagerUsesOnlySelectedAllowlistedInterface(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	var validated []string
	var created []string
	validate := func(name string) (bind.InterfaceInfo, error) {
		validated = append(validated, name)
		return validIface(), nil
	}
	factory := func(info bind.InterfaceInfo, _ config.Config, _ string, _ *log.Logger) Backend {
		created = append(created, info.Name)
		return &fakeBackend{local: local}
	}
	m, _ := testManager(t, cfg, local, nil, validate, factory, time.Hour)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer m.Stop(ctx)

	if len(validated) != 1 || validated[0] != "Ethernet" {
		t.Fatalf("validated interfaces = %v, want [Ethernet]", validated)
	}
	if len(created) != 1 || created[0] != "Ethernet" {
		t.Fatalf("backend interfaces = %v, want [Ethernet]", created)
	}
}

func TestManagerSerializesStartAndClose(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	var backend *fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend = &fakeBackend{
			local:        local,
			startEntered: entered,
			startGate:    gate,
		}
		return backend
	}
	m, _ := testManager(t, cfg, local, nil, nil, factory, 0)
	startErr := make(chan error, 1)
	go func() {
		startErr <- m.Start(context.Background())
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("backend Start was not entered")
	}
	stopDone := make(chan error, 1)
	go func() {
		stopDone <- m.Stop(context.Background())
	}()
	time.Sleep(30 * time.Millisecond)
	if backend.closeCalls.Load() != 0 {
		t.Fatal("backend Close was called concurrently with Start")
	}
	statusDone := make(chan struct{})
	go func() {
		_, _ = m.Status(context.Background())
		close(statusDone)
	}()
	select {
	case <-statusDone:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("Status blocked behind a slow Start")
	}

	close(gate)
	if err := <-startErr; err != nil {
		t.Fatalf("Start() = %v", err)
	}
	if err := <-stopDone; err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	if backend.overlap.Load() {
		t.Fatal("backend Start and Close overlapped")
	}
	if backend.closeCalls.Load() != 1 {
		t.Fatalf("backend Close calls = %d, want 1", backend.closeCalls.Load())
	}
}

func TestManagerApplyExitNodeAndRestart(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	var backendsMu sync.Mutex
	var backends []*fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend := &fakeBackend{local: local}
		backendsMu.Lock()
		backends = append(backends, backend)
		backendsMu.Unlock()
		return backend
	}
	m, store := testManager(t, cfg, local, nil, nil, factory, 0)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if local.editCount() != 1 {
		t.Fatalf("startup edits = %d, want 1", local.editCount())
	}

	if err := m.ApplyExitNode(ctx, "missing-peer"); !errors.Is(err, ErrInvalidExitNode) {
		t.Fatalf("ApplyExitNode(missing-peer) = %v, want ErrInvalidExitNode", err)
	}
	if local.editCount() != 1 {
		t.Fatal("invalid exit node modified prefs")
	}

	if err := m.ApplyExitNode(ctx, "peer-one"); err != nil {
		t.Fatalf("ApplyExitNode(peer-one) = %v", err)
	}
	edit := local.lastEdit()
	if !edit.ExitNodeIPSet || edit.ExitNodeIP != netip.MustParseAddr("100.64.0.2") {
		t.Fatalf("peer exit node prefs = %+v", edit)
	}
	if !edit.AutoExitNodeSet || edit.AutoExitNode != "" || !edit.ExitNodeIDSet || edit.ExitNodeID != "" {
		t.Fatalf("peer exit node did not clear conflicting fields: %+v", edit)
	}

	if err := m.ApplyExitNode(ctx, ""); err != nil {
		t.Fatalf("ApplyExitNode(empty) = %v", err)
	}
	edit = local.lastEdit()
	if !edit.ExitNodeIPSet || edit.ExitNodeIP.IsValid() || !edit.ExitNodeIDSet || !edit.AutoExitNodeSet {
		t.Fatalf("empty exit node did not clear prefs: %+v", edit)
	}

	next := store.Current()
	next.Hostname = "new-hostname"
	if err := store.Save(next); err != nil {
		t.Fatal(err)
	}
	if err := m.Restart(ctx); err != nil {
		t.Fatalf("Restart() = %v", err)
	}
	backendsMu.Lock()
	backendCount := len(backends)
	first := backends[0]
	second := backends[len(backends)-1]
	backendsMu.Unlock()
	if backendCount != 2 {
		t.Fatalf("backends after restart = %d, want 2", backendCount)
	}
	if first.closeCalls.Load() != 1 || second.startCalls.Load() != 1 {
		t.Fatalf("restart backend calls close/start = %d/%d", first.closeCalls.Load(), second.startCalls.Load())
	}
	status, err := m.Status(ctx)
	if err != nil || status.State != StateRunning || status.Config.Hostname != "new-hostname" {
		t.Fatalf("Status(after restart) = %+v, %v", status, err)
	}
	_ = m.Stop(ctx)
}

func TestManagerProxyStartFailureIsReported(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	proxy := &fakeProxy{startErr: errors.New("listen tcp 127.0.0.1:7891: bind: address already in use")}
	var backend *fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend = &fakeBackend{local: local}
		return backend
	}
	m, _ := testManager(t, cfg, local, proxy, nil, factory, 0)
	ctx := context.Background()
	if err := m.Start(ctx); err == nil {
		t.Fatal("Start() = nil, want proxy bind error")
	}
	status, err := m.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateFailed || status.Proxy.Listening || status.Proxy.Error == "" || status.Error == "" {
		t.Fatalf("Status(proxy failure) = %+v", status)
	}
	if status.BackendState != "Running" {
		t.Fatalf("BackendState = %q, want Running", status.BackendState)
	}
	_ = m.Stop(ctx)
	if backend.closeCalls.Load() != 1 {
		t.Fatalf("backend Close calls = %d, want 1", backend.closeCalls.Load())
	}
}

func TestManagerProxyErrorClearsWhenProxyRecovers(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	proxy := &fakeProxy{startErr: errors.New("listen tcp 127.0.0.1:7891: bind: address already in use")}
	m, _ := testManager(t, cfg, local, proxy, nil, nil, 0)
	ctx := context.Background()
	if err := m.Start(ctx); err == nil {
		t.Fatal("Start() = nil, want proxy bind error")
	}
	status, err := m.Status(ctx)
	if err != nil || status.State != StateFailed {
		t.Fatalf("Status(failed proxy) = %+v, %v", status, err)
	}
	proxy.mu.Lock()
	proxy.startErr = nil
	proxy.mu.Unlock()
	if err := proxy.Start(cfg.ListenAddr); err != nil {
		t.Fatalf("proxy.Start(recovered) = %v", err)
	}
	status, err = m.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateRunning || status.Error != "" || !status.Proxy.Listening || status.Proxy.Error != "" {
		t.Fatalf("Status(recovered proxy) = %+v", status)
	}
	_ = m.Stop(ctx)
}

func TestManagerStatusQueryTimeout(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	m, _ := testManager(t, cfg, local, nil, nil, nil, 0)
	m.statusTimeout = 50 * time.Millisecond
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	local.setBlockStatus(true)
	start := time.Now()
	status, err := m.Status(ctx)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Status(blocked) = %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("Status(blocked) took %v, want bounded timeout", elapsed)
	}
	if status.State != StateFailed || status.Error == "" {
		t.Fatalf("Status(blocked) = %+v, want failed with error", status)
	}
	local.setBlockStatus(false)
	_ = m.Stop(ctx)
}

func TestManagerBackendStartFailureDoesNotCallClose(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	var backend *fakeBackend
	factory := func(bind.InterfaceInfo, config.Config, string, *log.Logger) Backend {
		backend = &fakeBackend{local: local, startErr: errors.New("start failed")}
		return backend
	}
	m, _ := testManager(t, cfg, local, nil, nil, factory, 0)
	if err := m.Start(context.Background()); err == nil {
		t.Fatal("Start() = nil, want error")
	}
	if backend.closeCalls.Load() != 0 {
		t.Fatalf("Close called %d times after failed Start", backend.closeCalls.Load())
	}
	status, err := m.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateFailed || !strings.Contains(status.Error, "start failed") {
		t.Fatalf("Status(start failure) = %+v", status)
	}
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", timeout)
}

func assertEventOrder(t *testing.T, events []string, first, second string) {
	t.Helper()
	firstIndex, secondIndex := -1, -1
	for i, event := range events {
		if event == first && firstIndex == -1 {
			firstIndex = i
		}
		if event == second && firstIndex != -1 && i > firstIndex {
			secondIndex = i
			break
		}
	}
	if firstIndex == -1 || secondIndex == -1 {
		t.Fatalf("events %v missing ordered %q -> %q", events, first, second)
	}
}
