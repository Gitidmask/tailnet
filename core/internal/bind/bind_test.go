package bind

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSortInterfaces(t *testing.T) {
	items := []InterfaceInfo{
		{Name: "zeta", Index: 5, Up: true, Loopback: false},
		{Name: "Loopback", Index: 1, Up: true, Loopback: true},
		{Name: "Down", Index: 6, Up: false, Loopback: false},
		{Name: "alpha", Index: 7, Up: true, Loopback: false},
		{Name: "Beta", Index: 8, Up: true, Loopback: false},
	}
	sortInterfaces(items)
	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, item.Name)
	}
	want := []string{"alpha", "Beta", "zeta", "Down", "Loopback"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sorted order = %v, want %v", got, want)
		}
	}
}

func TestValidateInfo(t *testing.T) {
	valid := InterfaceInfo{
		Name:      "Ethernet",
		Index:     12,
		Addresses: []string{"192.168.1.20/24"},
		Up:        true,
	}
	if err := validateInfo(valid); err != nil {
		t.Fatalf("validateInfo(valid) = %v", err)
	}
	valid.Addresses = []string{"2001:db8::20/64"}
	if err := validateInfo(valid); err != nil {
		t.Fatalf("validateInfo(valid IPv6) = %v", err)
	}

	tests := []struct {
		name string
		info InterfaceInfo
	}{
		{name: "down", info: InterfaceInfo{Name: "x", Addresses: []string{"192.168.1.20/24"}, Up: false}},
		{name: "loopback", info: InterfaceInfo{Name: "x", Addresses: []string{"192.168.1.20/24"}, Up: true, Loopback: true}},
		{name: "no addresses", info: InterfaceInfo{Name: "x", Up: true}},
		{name: "loopback address only", info: InterfaceInfo{Name: "x", Addresses: []string{"127.0.0.1/8", "::1/128"}, Up: true}},
		{name: "link-local only", info: InterfaceInfo{Name: "x", Addresses: []string{"169.254.1.2/16", "fe80::1/64"}, Up: true}},
		{name: "unspecified only", info: InterfaceInfo{Name: "x", Addresses: []string{"0.0.0.0/0"}, Up: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateInfo(test.info); err == nil {
				t.Fatalf("validateInfo(%+v) = nil, want error", test.info)
			}
		})
	}
}

func TestValidateMissingAndEmpty(t *testing.T) {
	if _, err := Validate(""); err == nil {
		t.Fatal("Validate(empty) = nil, want error")
	}
	if _, err := Validate("tailnet-interface-that-does-not-exist-xyz"); err == nil {
		t.Fatal("Validate(missing) = nil, want error")
	}
}

func TestListInterfacesAndValidateRealInterfaces(t *testing.T) {
	interfaces, err := ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces() = %v", err)
	}
	if len(interfaces) == 0 {
		t.Skip("OS reported no network interfaces")
	}
	assertSortedInterfaces(t, interfaces)

	var loopback *InterfaceInfo
	var eligible *InterfaceInfo
	for i := range interfaces {
		info := &interfaces[i]
		if info.Addresses == nil {
			t.Fatalf("interface %q has nil Addresses", info.Name)
		}
		if info.Loopback && loopback == nil {
			loopback = info
		}
		if !info.Loopback && info.Up && validateInfo(*info) == nil && eligible == nil {
			eligible = info
		}
	}

	if loopback != nil {
		if _, err := Validate(loopback.Name); err == nil {
			t.Fatalf("Validate(loopback %q) = nil, want error", loopback.Name)
		}
	}
	if eligible != nil {
		got, err := Validate(eligible.Name)
		if err != nil {
			t.Fatalf("Validate(%q) = %v, want nil", eligible.Name, err)
		}
		if got.Name != eligible.Name || got.Index != eligible.Index {
			t.Fatalf("Validate(%q) = %+v, want matching interface", eligible.Name, got)
		}
	}
}

func assertSortedInterfaces(t *testing.T, items []InterfaceInfo) {
	t.Helper()
	for i := 1; i < len(items); i++ {
		prev, cur := items[i-1], items[i]
		if interfaceLess(cur, prev) {
			t.Fatalf("interfaces not sorted at %d: %q before %q", i, prev.Name, cur.Name)
		}
	}
}

func TestFamilySelection(t *testing.T) {
	tests := []struct {
		network string
		want4   bool
		want6   bool
		wantErr bool
	}{
		{network: "tcp", want4: true, want6: true},
		{network: "tcp4", want4: true},
		{network: "tcp6", want6: true},
		{network: "udp", want4: true, want6: true},
		{network: "udp4", want4: true},
		{network: "udp6", want6: true},
		{network: "unix", wantErr: true},
		{network: "", wantErr: true},
	}
	for _, test := range tests {
		want4, want6, err := selectFamilies(test.network)
		if test.wantErr {
			if err == nil {
				t.Errorf("selectFamilies(%q) = %v, %v, want error", test.network, want4, want6)
			}
			continue
		}
		if err != nil {
			t.Errorf("selectFamilies(%q) = %v", test.network, err)
			continue
		}
		if want4 != test.want4 || want6 != test.want6 {
			t.Errorf("selectFamilies(%q) = (%v,%v), want (%v,%v)", test.network, want4, want6, test.want4, test.want6)
		}
	}
}

func TestResolveBindErrors(t *testing.T) {
	err4 := errors.New("ipv4 failed")
	err6 := errors.New("ipv6 failed")

	if got := resolveBindErrors("tcp", err4, nil); got != nil {
		t.Fatalf("dual-stack with IPv4 failure = %v, want nil", got)
	}
	if got := resolveBindErrors("tcp", nil, err6); got != nil {
		t.Fatalf("dual-stack with IPv6 failure = %v, want nil", got)
	}
	got := resolveBindErrors("tcp", err4, err6)
	if got == nil || !strings.Contains(got.Error(), err4.Error()) || !strings.Contains(got.Error(), err6.Error()) {
		t.Fatalf("dual-stack with both failures = %v, want both errors", got)
	}
	if got := resolveBindErrors("tcp4", err4, nil); !errors.Is(got, err4) {
		t.Fatalf("tcp4 failure = %v, want %v", got, err4)
	}
	if got := resolveBindErrors("tcp4", nil, err6); got != nil {
		t.Fatalf("tcp4 with IPv6-only failure = %v, want nil", got)
	}
	if got := resolveBindErrors("tcp6", nil, err6); !errors.Is(got, err6) {
		t.Fatalf("tcp6 failure = %v, want %v", got, err6)
	}
	if got := resolveBindErrors("tcp6", err4, nil); got != nil {
		t.Fatalf("tcp6 with IPv4-only failure = %v, want nil", got)
	}
}

func TestShouldBindAddress(t *testing.T) {
	tests := []struct {
		address string
		listen  bool
		want    bool
	}{
		{address: "127.0.0.1:80", want: false},
		{address: "[::1]:80", want: false},
		{address: "0.0.0.0:0", listen: true, want: true},
		{address: ":0", listen: true, want: true},
		{address: "192.168.1.10:0", listen: true, want: true},
		{address: "203.0.113.5:443", want: true},
		{address: "169.254.1.2:53", want: true},
		{address: "[fe80::1]:53", want: true},
		{address: "239.255.255.250:1900", want: true},
		{address: "[ff02::1]:1900", want: true},
		{address: "255.255.255.255:67", want: true},
	}
	for _, test := range tests {
		if got := shouldBindAddress(test.address); got != test.want {
			t.Errorf("shouldBindAddress(%q) = %v, want %v", test.address, got, test.want)
		}
	}
}

func TestPacketListenAddress(t *testing.T) {
	info := InterfaceInfo{
		Name:      "WLAN",
		Index:     12,
		Addresses: []string{"192.168.1.20/24", "2001:db8::20/64"},
	}
	tests := []struct {
		name    string
		network string
		address string
		want    string
		wantErr bool
	}{
		{name: "ipv4 wildcard", network: "udp4", address: ":0", want: "192.168.1.20:0"},
		{name: "ipv4 zero", network: "udp4", address: "0.0.0.0:0", want: "192.168.1.20:0"},
		{name: "ipv6 wildcard", network: "udp6", address: ":0", want: "[2001:db8::20]:0"},
		{name: "loopback", network: "udp4", address: "127.0.0.1:0", want: "127.0.0.1:0"},
		{name: "foreign address", network: "udp4", address: "10.0.0.8:0", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := packetListenAddress(info, test.network, test.address)
			if test.wantErr {
				if err == nil {
					t.Fatalf("packetListenAddress(%q, %q) = %q, want error", test.network, test.address, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("packetListenAddress(%q, %q) = %v", test.network, test.address, err)
			}
			if got != test.want {
				t.Fatalf("packetListenAddress(%q, %q) = %q, want %q", test.network, test.address, got, test.want)
			}
		})
	}
	v6Only := InterfaceInfo{Name: "v6only", Index: 13, Addresses: []string{"2001:db8::21/64"}}
	if _, err := packetListenAddress(v6Only, "udp4", ":0"); err == nil {
		t.Fatal("packetListenAddress(udp4 without IPv4) = nil error, want fail-closed")
	}
}

func TestBoundDialerAndListenerWorkOnLoopbackTCP(t *testing.T) {
	loopbackIndex := loopbackInterfaceIndex(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listenConfig := NewListenConfig(loopbackIndex)
	listener, err := listenConfig.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen(tcp4 loopback) = %v", err)
	}
	defer listener.Close()

	accepted := make(chan net.Conn, 1)
	acceptErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			acceptErr <- err
			return
		}
		accepted <- conn
	}()

	dialer := NewDialer(loopbackIndex)
	conn, err := dialer.DialContext(ctx, "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatalf("DialContext(tcp4 loopback) = %v", err)
	}
	defer conn.Close()
	select {
	case serverConn := <-accepted:
		defer serverConn.Close()
		if _, err := conn.Write([]byte("ping")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 4)
		if _, err := serverConn.Read(buf); err != nil {
			t.Fatal(err)
		}
		if string(buf) != "ping" {
			t.Fatalf("server read %q, want ping", buf)
		}
	case err := <-acceptErr:
		t.Fatalf("Accept() = %v", err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for Accept")
	}
}

func TestBoundDialerAndListenerWorkOnLoopbackUDP(t *testing.T) {
	loopbackIndex := loopbackInterfaceIndex(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listenConfig := NewListenConfig(loopbackIndex)
	packetConn, err := listenConfig.ListenPacket(ctx, "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket(udp4 loopback) = %v", err)
	}
	defer packetConn.Close()

	dialer := NewDialer(loopbackIndex)
	conn, err := dialer.DialContext(ctx, "udp4", packetConn.LocalAddr().String())
	if err != nil {
		t.Fatalf("DialContext(udp4 loopback) = %v", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("udp-ping")); err != nil {
		t.Fatal(err)
	}
	if err := packetConn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 32)
	n, addr, err := packetConn.ReadFrom(buf)
	if err != nil {
		t.Fatalf("ReadFrom() = %v", err)
	}
	if string(buf[:n]) != "udp-ping" {
		t.Fatalf("ReadFrom() = %q, want udp-ping", buf[:n])
	}
	if addr == nil {
		t.Fatal("ReadFrom() returned nil address")
	}
}

func loopbackInterfaceIndex(t *testing.T) int {
	t.Helper()
	interfaces, err := ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces() = %v", err)
	}
	for _, info := range interfaces {
		if info.Loopback {
			return info.Index
		}
	}
	return 0
}
