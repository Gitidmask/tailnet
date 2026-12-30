package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	mhttp "github.com/metacubex/http"
	"github.com/metacubex/tailscale/envknob"
	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/tsnet"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
)

type tsnetBackend struct {
	mu      sync.Mutex
	srv     *tsnet.Server
	started bool
	closed  bool
	authKey string
}

func newTSNetBackend(info bind.InterfaceInfo, cfg config.Config, stateDir string, store ipn.StateStore, logger *log.Logger) Backend {
	return &tsnetBackend{
		srv:     newTSNetServer(info, cfg, stateDir, store, logger),
		authKey: cfg.AuthKey,
	}
}

func newTSNetServer(info bind.InterfaceInfo, cfg config.Config, stateDir string, store ipn.StateStore, logger *log.Logger) *tsnet.Server {
	envknob.SetNoLogsNoSupport()
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	boundDialer := bind.NewDialer(info.Index)
	dnsDialer := bind.NewDialer(info.Index)
	resolver := newBoundResolver(dnsDialer)
	boundDialer.Resolver = resolver
	configureDefaultTransport(boundDialer)
	listenConfig := bind.NewListenConfigForInterface(info)
	logf := func(format string, args ...any) {
		message := fmt.Sprintf(format, args...)
		if cfg.AuthKey != "" {
			message = strings.ReplaceAll(message, cfg.AuthKey, "[redacted]")
		}
		logger.Printf("tsnet: %s", message)
	}
	return &tsnet.Server{
		Dir:        stateDir,
		Store:      store,
		Hostname:   cfg.Hostname,
		AuthKey:    cfg.AuthKey,
		ControlURL: cfg.ControlURL,
		Ephemeral:  cfg.Ephemeral,
		SystemDialer: func(ctx context.Context, network, address string) (net.Conn, error) {
			return boundDialer.DialContext(ctx, network, address)
		},
		SystemPacketListener: func(ctx context.Context, network, address string) (net.PacketConn, error) {
			return listenConfig.ListenPacket(ctx, network, address)
		},
		LookupHook: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return resolver.LookupNetIP(ctx, "ip", host)
		},
		UserLogf: logf,
		Logf:     logf,
	}
}

var (
	defaultTransportOnce   sync.Once
	defaultTransportDialer atomic.Pointer[net.Dialer]
)

func configureDefaultTransport(dialer *net.Dialer) {
	defaultTransportDialer.Store(dialer)
	defaultTransportOnce.Do(func() {
		transport, ok := mhttp.DefaultTransport.(*mhttp.Transport)
		if !ok {
			return
		}
		transport.Proxy = nil
		transport.Dial = nil
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			current := defaultTransportDialer.Load()
			if current == nil {
				return nil, errors.New("bound dialer is not configured")
			}
			return current.DialContext(ctx, network, address)
		}
		transport.DialTLS = nil
		transport.DialTLSContext = nil
	})
}

func newBoundResolver(dialer *net.Dialer) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid DNS server address %q: %w", address, err)
			}
			if _, err := netip.ParseAddr(host); err != nil {
				return nil, fmt.Errorf("DNS server address %q must be an IP address", host)
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
}

func (b *tsnetBackend) Start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errors.New("tsnet backend is closed")
	}
	if b.started {
		return nil
	}
	if b.srv == nil {
		return errors.New("tsnet server is nil")
	}
	if b.srv.Store == nil {
		return errors.New("encrypted state store is required")
	}
	if err := os.MkdirAll(b.srv.Dir, 0o700); err != nil {
		return fmt.Errorf("create tsnet state directory %s: %w", b.srv.Dir, err)
	}
	_ = os.Chmod(b.srv.Dir, 0o700)
	if err := b.srv.Start(); err != nil {
		return fmt.Errorf("start tsnet: %w", b.redactError(err))
	}
	b.started = true
	return nil
}

func (b *tsnetBackend) redactError(err error) error {
	if err == nil || b.authKey == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), b.authKey, "[redacted]"))
}

func (b *tsnetBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.started || b.closed {
		return nil
	}
	b.closed = true
	if err := b.srv.Close(); err != nil {
		return fmt.Errorf("close tsnet: %w", b.redactError(err))
	}
	return nil
}

func (b *tsnetBackend) LocalClient() (LocalClient, error) {
	b.mu.Lock()
	ready := b.started && !b.closed && b.srv != nil
	srv := b.srv
	b.mu.Unlock()
	if !ready {
		return nil, errors.New("tsnet backend is not started")
	}
	client, err := srv.LocalClient()
	if err != nil {
		return nil, fmt.Errorf("open tsnet local client: %w", err)
	}
	return client, nil
}

func (b *tsnetBackend) Plan(ctx context.Context, network, addr string) (netip.AddrPort, bool, error) {
	b.mu.Lock()
	ready := b.started && !b.closed && b.srv != nil
	srv := b.srv
	b.mu.Unlock()
	if !ready {
		return netip.AddrPort{}, false, errors.New("tsnet backend is not started")
	}
	sys := srv.Sys()
	if sys == nil {
		return netip.AddrPort{}, false, errors.New("tsnet system is not initialized")
	}
	dialer, ok := sys.Dialer.GetOK()
	if !ok || dialer == nil {
		return netip.AddrPort{}, false, errors.New("tsnet dialer is not initialized")
	}
	return dialer.UserDialPlan(ctx, network, addr)
}

func (b *tsnetBackend) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	b.mu.Lock()
	ready := b.started && !b.closed && b.srv != nil
	srv := b.srv
	b.mu.Unlock()
	if !ready {
		return nil, errors.New("tsnet backend is not started")
	}
	conn, err := srv.Dial(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dial via tsnet: %w", err)
	}
	return conn, nil
}
