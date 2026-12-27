package bind

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveBoundDialerUsesOnlySelectedInterface(t *testing.T) {
	name := strings.TrimSpace(os.Getenv("TAILNET_LIVE_INTERFACE"))
	target := strings.TrimSpace(os.Getenv("TAILNET_LIVE_TARGET"))
	if name == "" || target == "" {
		t.Skip("set TAILNET_LIVE_INTERFACE and TAILNET_LIVE_TARGET to run the live interface-binding test")
	}
	info, err := Validate(name)
	if err != nil {
		t.Fatalf("Validate(%q) = %v", name, err)
	}

	firstIP := dialThroughInterface(t, info, target)
	assertAddressBelongsTo(t, info, firstIP)
	t.Logf("bound to %q index=%d; target=%s local=%s", info.Name, info.Index, target, firstIP)

	altName := strings.TrimSpace(os.Getenv("TAILNET_LIVE_ALT_INTERFACE"))
	if altName == "" {
		return
	}
	alt, err := Validate(altName)
	if err != nil {
		t.Fatalf("Validate(%q) = %v", altName, err)
	}
	altIP := dialThroughInterface(t, alt, target)
	assertAddressBelongsTo(t, alt, altIP)
	if alt.Index != info.Index && altIP == firstIP {
		t.Fatalf(
			"alternate interface %q index=%d reused source IP %s from %q index=%d",
			alt.Name,
			alt.Index,
			altIP,
			info.Name,
			info.Index,
		)
	}
	t.Logf("bound to %q index=%d; target=%s local=%s", alt.Name, alt.Index, target, altIP)
}

func TestLiveInvalidInterfaceIndexFailsClosed(t *testing.T) {
	target := strings.TrimSpace(os.Getenv("TAILNET_LIVE_TARGET"))
	if target == "" {
		t.Skip("set TAILNET_LIVE_TARGET to run the live interface-binding test")
	}
	const invalidIndex = 1 << 20
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := NewDialer(invalidIndex).DialContext(ctx, "tcp4", target)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("dial with invalid interface index %d succeeded via %s; expected fail-closed error", invalidIndex, conn.LocalAddr())
	}
	t.Logf("invalid interface index %d rejected: %v", invalidIndex, err)
}

func dialThroughInterface(t *testing.T, info InterfaceInfo, target string) netip.Addr {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := NewDialer(info.Index).DialContext(ctx, "tcp4", target)
	if err != nil {
		t.Fatalf("dial %s via interface %q index=%d: %v", target, info.Name, info.Index, err)
	}
	defer conn.Close()
	tcpAddr, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok || tcpAddr.IP == nil {
		t.Fatalf("local address for %q = %T, want *net.TCPAddr", info.Name, conn.LocalAddr())
	}
	local, ok := netip.AddrFromSlice(tcpAddr.IP)
	if !ok {
		t.Fatalf("local address %q is not a valid IP", tcpAddr.IP.String())
	}
	return local.Unmap()
}

func assertAddressBelongsTo(t *testing.T, info InterfaceInfo, addr netip.Addr) {
	t.Helper()
	for _, raw := range info.Addresses {
		candidate, ok := parseAddress(raw)
		if !ok {
			continue
		}
		if candidate.Unmap() == addr {
			return
		}
	}
	t.Fatalf("local source IP %s does not belong to selected interface %q (%v)", addr, info.Name, info.Addresses)
}
