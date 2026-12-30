package runtime

import (
	"bytes"
	"context"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metacubex/tailscale/feature/buildfeatures"
	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/net/netutil"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
)

type testStateStore struct{}

func (testStateStore) ReadState(ipn.StateKey) ([]byte, error) {
	return nil, ipn.ErrStateNotExist
}

func (testStateStore) WriteState(ipn.StateKey, []byte) error {
	return nil
}

func TestNewTSNetServerUsesBoundNetworking(t *testing.T) {
	t.Setenv("TS_NO_LOGS_NO_SUPPORT", "")
	cfg := config.Default()
	cfg.Hostname = "node-host"
	cfg.AuthKey = "tskey-secret-value"
	cfg.ControlURL = "https://control.example"
	cfg.Ephemeral = true
	stateDir := filepath.Join(t.TempDir(), "state")
	logger := log.New(&bytes.Buffer{}, "", 0)

	server := newTSNetServer(validIface(), cfg, stateDir, testStateStore{}, logger)
	if server == nil {
		t.Fatal("newTSNetServer returned nil")
	}
	if server.Dir != stateDir || server.Hostname != cfg.Hostname || server.AuthKey != cfg.AuthKey ||
		server.ControlURL != cfg.ControlURL || server.Ephemeral != cfg.Ephemeral {
		t.Fatalf("server fields = Dir:%q Hostname:%q ControlURL:%q Ephemeral:%v", server.Dir, server.Hostname, server.ControlURL, server.Ephemeral)
	}
	if server.Store == nil {
		t.Fatal("server.Store is nil, want encrypted state store")
	}
	if server.SystemDialer == nil || server.SystemPacketListener == nil || server.LookupHook == nil {
		t.Fatal("tsnet server missing bound networking callbacks")
	}
	if server.UserLogf == nil || server.Logf == nil {
		t.Fatal("tsnet server missing log callbacks")
	}
	if got := os.Getenv("TS_NO_LOGS_NO_SUPPORT"); got != "true" {
		t.Fatalf("TS_NO_LOGS_NO_SUPPORT = %q, want true", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
		accepted <- err
	}()
	conn, err := server.SystemDialer(ctx, "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatalf("SystemDialer(loopback) = %v", err)
	}
	_ = conn.Close()
	if err := <-accepted; err != nil {
		t.Fatalf("Accept() = %v", err)
	}

	packetConn, err := server.SystemPacketListener(ctx, "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("SystemPacketListener(loopback) = %v", err)
	}
	_ = packetConn.Close()
}

func TestTSNetBackendLifecycleGuards(t *testing.T) {
	cfg := config.Default()
	backend := newTSNetBackend(validIface(), cfg, filepath.Join(t.TempDir(), "state"), testStateStore{}, log.New(&bytes.Buffer{}, "", 0))
	if backend == nil {
		t.Fatal("newTSNetBackend returned nil")
	}
	if err := backend.Close(); err != nil {
		t.Fatalf("Close(before Start) = %v, want nil", err)
	}
	if _, err := backend.LocalClient(); err == nil {
		t.Fatal("LocalClient(before Start) = nil, want error")
	}
	if _, _, err := backend.Plan(context.Background(), "tcp", "example.com:80"); err == nil {
		t.Fatal("Plan(before Start) = nil, want error")
	}
}

func TestNewTSNetServerRedactsAuthKeyInLogs(t *testing.T) {
	var output bytes.Buffer
	cfg := config.Default()
	cfg.AuthKey = "tskey-super-secret-value"
	server := newTSNetServer(validIface(), cfg, filepath.Join(t.TempDir(), "state"), testStateStore{}, log.New(&output, "", 0))
	server.UserLogf("user log includes %s", cfg.AuthKey)
	server.Logf("debug log includes %s", cfg.AuthKey)
	if strings.Contains(output.String(), cfg.AuthKey) {
		t.Fatalf("tsnet log leaked authKey: %q", output.String())
	}
	if !strings.Contains(output.String(), "[redacted]") {
		t.Fatalf("tsnet log did not contain redaction marker: %q", output.String())
	}
}

func TestNewTSNetServerDisablesSystemProxy(t *testing.T) {
	if buildfeatures.HasUseProxy {
		t.Fatal("tailnet-core must be built without system proxy support")
	}
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "http://127.0.0.1:1")

	newTSNetServer(validIface(), config.Default(), t.TempDir(), testStateStore{}, nil)

	transport := netutil.NewDefaultTransport()
	if transport.Proxy != nil {
		t.Fatal("tsnet default transport still uses a system proxy")
	}
}

func TestNewTSNetServerPacketListenerBindsSelectedInterface(t *testing.T) {
	interfaces, err := bind.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces() = %v", err)
	}
	var eligible *bind.InterfaceInfo
	for i := range interfaces {
		info := &interfaces[i]
		if info.Loopback || !info.Up || len(info.Addresses) == 0 {
			continue
		}
		if interfaceHasIPv4(*info) {
			eligible = info
			break
		}
	}
	if eligible == nil {
		t.Skip("no eligible IPv4 interface")
	}

	server := newTSNetServer(*eligible, config.Default(), t.TempDir(), testStateStore{}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pc, err := server.SystemPacketListener(ctx, "udp4", ":0")
	if err != nil {
		t.Fatalf("SystemPacketListener(udp4 :0) = %v", err)
	}
	defer pc.Close()
	addr, ok := pc.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("LocalAddr() = %T, want *net.UDPAddr", pc.LocalAddr())
	}
	if !interfaceHasIP(*eligible, addr.IP) {
		t.Fatalf("packet listener bound to %s, want an address of %q (%v)", addr.IP, eligible.Name, eligible.Addresses)
	}
}

func TestNewBoundResolverRejectsHostnameServer(t *testing.T) {
	resolver := newBoundResolver(bind.NewDialer(1))
	if _, err := resolver.Dial(context.Background(), "udp", "dns.example:53"); err == nil {
		t.Fatal("resolver accepted a hostname DNS server address")
	}
}

func interfaceHasIPv4(info bind.InterfaceInfo) bool {
	for _, raw := range info.Addresses {
		if addr, ok := parseTestAddress(raw); ok && addr.Is4() {
			return true
		}
	}
	return false
}

func interfaceHasIP(info bind.InterfaceInfo, ip net.IP) bool {
	target, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	target = target.Unmap()
	for _, raw := range info.Addresses {
		if addr, ok := parseTestAddress(raw); ok && addr.Unmap() == target {
			return true
		}
	}
	return false
}

func parseTestAddress(raw string) (netip.Addr, bool) {
	if prefix, err := netip.ParsePrefix(raw); err == nil {
		return prefix.Addr(), true
	}
	if addr, err := netip.ParseAddr(raw); err == nil {
		return addr, true
	}
	return netip.Addr{}, false
}
