package runtime

import (
	"context"
	"errors"
	"log"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
)

const (
	StateUnconfigured  = "unconfigured"
	StateStarting      = "starting"
	StateNeedsLogin    = "needs_login"
	StateNeedsApproval = "needs_approval"
	StateRunning       = "running"
	StateStopped       = "stopped"
	StateFailed        = "failed"
)

var (
	ErrNotRunning      = errors.New("tailnet runtime is not running")
	ErrInvalidAddress  = errors.New("invalid Tailscale address")
	ErrInvalidExitNode = errors.New("invalid exit node")
)

type ProxyStatus struct {
	Listening bool     `json:"listening"`
	Address   string   `json:"address"`
	Protocols []string `json:"protocols"`
	Error     string   `json:"error"`
}

type ForwardStatus struct {
	Listen    string `json:"listen"`
	Target    string `json:"target"`
	Listening bool   `json:"listening"`
	Error     string `json:"error"`
}

type ProxyController interface {
	Start(address string) error
	Stop() error
	Status(address string) ProxyStatus
}

type ForwardStatusProvider interface {
	ForwardsStatus() []ForwardStatus
}

type LocalClient interface {
	Status(context.Context) (*ipnstate.Status, error)
	CurrentDERPMap(context.Context) (*tailcfg.DERPMap, error)
	EditPrefs(context.Context, *ipn.MaskedPrefs) (*ipn.Prefs, error)
	StartLoginInteractive(context.Context) error
	Logout(context.Context) error
	Ping(context.Context, netip.Addr, tailcfg.PingType) (*ipnstate.PingResult, error)
}

type Backend interface {
	Start() error
	Close() error
	LocalClient() (LocalClient, error)
	Plan(ctx context.Context, network, addr string) (netip.AddrPort, bool, error)
	Dial(ctx context.Context, network, addr string) (net.Conn, error)
}

type BackendFactory func(info bind.InterfaceInfo, cfg config.Config, stateDir string, logger *log.Logger) Backend

type Options struct {
	Store             *config.Store
	DataDir           string
	Proxy             ProxyController
	Logger            *log.Logger
	ValidateInterface func(name string) (bind.InterfaceInfo, error)
	NewBackend        BackendFactory
	NewStateStore     func(stateDir string) (ipn.StateStore, error)
	PollInterval      time.Duration
	StatusTimeout     time.Duration
}

type Peer struct {
	ID             string   `json:"id"`
	Hostname       string   `json:"hostname"`
	OS             string   `json:"os"`
	Online         bool     `json:"online"`
	Active         bool     `json:"active"`
	Direct         bool     `json:"direct"`
	PeerRelay      string   `json:"peerRelay"`
	Relay          string   `json:"relay"`
	RelayName      string   `json:"relayName"`
	ExitNodeOption bool     `json:"exitNodeOption"`
	ExitNode       bool     `json:"exitNode"`
	RxBytes        int64    `json:"rxBytes"`
	TxBytes        int64    `json:"txBytes"`
	LastSeen       string   `json:"lastSeen"`
	Addresses      []string `json:"addresses"`
}

type InterfaceStatus struct {
	Name      string `json:"name"`
	Index     int    `json:"index"`
	Available bool   `json:"available"`
	Error     string `json:"error"`
}

type Status struct {
	State          string                `json:"state"`
	BackendState   string                `json:"backendState"`
	Error          string                `json:"error"`
	AuthURL        string                `json:"authUrl"`
	Hostname       string                `json:"hostname"`
	Addresses      []string              `json:"addresses"`
	MagicDNSSuffix string                `json:"magicDnsSuffix"`
	Online         bool                  `json:"online"`
	Health         []string              `json:"health"`
	Routes         []string              `json:"routes"`
	Peers          []Peer                `json:"peers"`
	ExitNode       string                `json:"exitNode"`
	Forwards       []ForwardStatus       `json:"forwards"`
	Config         config.Config         `json:"config"`
	Secrets        config.SecretPresence `json:"secrets"`
	Proxy          ProxyStatus           `json:"proxy"`
	Interface      InterfaceStatus       `json:"interface"`
	DataDir        string                `json:"dataDir"`
	ConfigPath     string                `json:"configPath"`
	Version        string                `json:"version"`
}

type PingResult struct {
	LatencyMS int    `json:"latencyMs"`
	Direct    bool   `json:"direct"`
	PeerRelay string `json:"peerRelay"`
	Relay     string `json:"relay"`
	RelayName string `json:"relayName"`
}

type Plan struct {
	AddrPort     netip.AddrPort
	ViaTailscale bool
}

type Manager struct {
	opts          Options
	statusTimeout time.Duration

	opMu sync.Mutex
	mu   sync.RWMutex

	backend          Backend
	active           bool
	generation       uint64
	monitorCancel    context.CancelFunc
	state            string
	backendState     string
	runtimeErr       string
	prefsErr         string
	proxyErr         string
	interfaceInfo    bind.InterfaceInfo
	interfaceOK      bool
	interfaceErr     string
	waitingInterface bool
	prefsApplied     bool
}

type snapshot struct {
	backend          Backend
	active           bool
	generation       uint64
	state            string
	backendState     string
	runtimeErr       string
	prefsErr         string
	proxyErr         string
	interfaceInfo    bind.InterfaceInfo
	interfaceOK      bool
	interfaceErr     string
	waitingInterface bool
	prefsApplied     bool
}
