package runtime

import (
	"bytes"
	"context"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metacubex/tailscale/ipn"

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
