package runtime

import (
	"math"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"
	"github.com/metacubex/tailscale/types/key"
	"github.com/metacubex/tailscale/types/views"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

func testNodeKey() key.NodePublic {
	return key.NewNode().Public()
}

func routesView(prefixes ...netip.Prefix) *views.Slice[netip.Prefix] {
	value := views.SliceOf(prefixes)
	return &value
}

func TestLatencyMilliseconds(t *testing.T) {
	tests := []struct {
		seconds float64
		want    int
	}{
		{seconds: 0, want: 1},
		{seconds: -1, want: 1},
		{seconds: math.NaN(), want: 1},
		{seconds: math.Inf(1), want: 1},
		{seconds: 0.0001, want: 1},
		{seconds: 0.0004, want: 1},
		{seconds: 0.0014, want: 1},
		{seconds: 0.0015, want: 2},
		{seconds: 0.029, want: 29},
		{seconds: 1.166, want: 1166},
	}
	for _, test := range tests {
		if got := latencyMilliseconds(test.seconds); got != test.want {
			t.Errorf("latencyMilliseconds(%v) = %d, want %d", test.seconds, got, test.want)
		}
	}
}

func TestRelayName(t *testing.T) {
	derpMap := &tailcfg.DERPMap{
		Regions: map[int]*tailcfg.DERPRegion{
			1: {RegionID: 1, RegionCode: "lax", RegionName: "Los Angeles"},
			2: {RegionID: 2, RegionCode: "xyz", RegionName: "XYZ"},
			3: {RegionID: 3, RegionCode: "fra", RegionName: " Frankfurt "},
			4: nil,
		},
	}
	if got := relayName(derpMap, "lax"); got != "Los Angeles" {
		t.Fatalf("relayName(lax) = %q, want Los Angeles", got)
	}
	if got := relayName(derpMap, " LAX "); got != "Los Angeles" {
		t.Fatalf("relayName( LAX ) = %q, want Los Angeles", got)
	}
	if got := relayName(derpMap, "xyz"); got != "" {
		t.Fatalf("relayName(xyz) = %q, want empty when region name equals code", got)
	}
	if got := relayName(derpMap, "fra"); got != "Frankfurt" {
		t.Fatalf("relayName(fra) = %q, want Frankfurt", got)
	}
	if got := relayName(derpMap, "unknown"); got != "" {
		t.Fatalf("relayName(unknown) = %q, want empty", got)
	}
	if got := relayName(nil, "lax"); got != "" {
		t.Fatalf("relayName(nil) = %q, want empty", got)
	}
	if got := relayName(derpMap, "  "); got != "" {
		t.Fatalf("relayName(blank) = %q, want empty", got)
	}
}

func TestCollectRoutesFiltersAndSorts(t *testing.T) {
	peerRoutes := routesView(
		netip.MustParsePrefix("10.20.0.5/24"),
		netip.MustParsePrefix("10.20.0.0/24"),
		netip.MustParsePrefix("192.168.50.1/24"),
		netip.MustParsePrefix("0.0.0.0/0"),
		netip.MustParsePrefix("::/0"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("100.100.100.0/24"),
		netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("224.0.0.0/4"),
		netip.MustParsePrefix("ff00::/8"),
		netip.Prefix{},
	)
	peers := map[key.NodePublic]*ipnstate.PeerStatus{
		testNodeKey(): {PrimaryRoutes: peerRoutes},
		testNodeKey(): {PrimaryRoutes: nil},
		testNodeKey(): nil,
	}

	got := collectRoutes(peers)
	want := []string{"10.20.0.0/24", "192.168.50.0/24"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("collectRoutes = %v, want %v", got, want)
	}
}

func TestBuildPeersSortsAndMapsFields(t *testing.T) {
	derpMap := &tailcfg.DERPMap{
		Regions: map[int]*tailcfg.DERPRegion{
			1: {RegionID: 1, RegionCode: "lax", RegionName: "Los Angeles"},
			2: {RegionID: 2, RegionCode: "fra", RegionName: "Frankfurt"},
		},
	}
	peers := map[key.NodePublic]*ipnstate.PeerStatus{
		testNodeKey(): {
			HostName:  "zeta-offline",
			OS:        "linux",
			Online:    false,
			Active:    false,
			CurAddr:   "",
			PeerRelay: "",
			Relay:     "fra",
			TailscaleIPs: []netip.Addr{
				netip.MustParseAddr("100.64.0.4"),
			},
		},
		testNodeKey(): {
			HostName:  "alpha",
			OS:        "windows",
			Online:    true,
			Active:    true,
			CurAddr:   "198.51.100.4:41641",
			PeerRelay: "203.0.113.2:40000:vni:1",
			Relay:     "lax",
			TailscaleIPs: []netip.Addr{
				netip.MustParseAddr("100.64.0.1"),
				netip.MustParseAddr("fd7a:115c:a1e0::1"),
			},
		},
		testNodeKey(): {
			HostName: "Beta",
			Online:   true,
			Relay:    "fra",
		},
		testNodeKey(): {
			DNSName: "dns-only.example.ts.net.",
			Online:  false,
			Relay:   "lax",
		},
		testNodeKey(): {
			Online: false,
			TailscaleIPs: []netip.Addr{
				netip.MustParseAddr("100.64.0.5"),
			},
		},
	}
	// Ensure determinism despite equal required sort keys by distinguishing relays.
	peers[testNodeKey()] = nil

	got := buildPeers(peers, derpMap)
	if len(got) != 5 {
		t.Fatalf("buildPeers returned %d peers, want 5", len(got))
	}
	if got[0].Hostname != "alpha" || got[0].Relay != "lax" || got[0].RelayName != "Los Angeles" {
		t.Fatalf("first peer = %+v", got[0])
	}
	if !got[0].Online || !got[0].Active || !got[0].Direct || got[0].OS != "windows" {
		t.Fatalf("first peer flags = %+v", got[0])
	}
	if got[0].PeerRelay != "203.0.113.2:40000:vni:1" {
		t.Fatalf("first peer peerRelay = %q", got[0].PeerRelay)
	}
	if want := []string{"100.64.0.1", "fd7a:115c:a1e0::1"}; !reflect.DeepEqual(got[0].Addresses, want) {
		t.Fatalf("first peer addresses = %v, want %v", got[0].Addresses, want)
	}
	if got[1].Hostname != "Beta" || got[1].Direct {
		t.Fatalf("second peer = %+v", got[1])
	}
	if got[2].Hostname != "100.64.0.5" {
		t.Fatalf("third peer hostname = %q, want IP fallback", got[2].Hostname)
	}
	if got[3].Hostname != "dns-only.example.ts.net" {
		t.Fatalf("fourth peer hostname = %q, want DNS fallback", got[3].Hostname)
	}
	if got[4].Hostname != "zeta-offline" || got[4].Online || got[4].RelayName != "Frankfurt" {
		t.Fatalf("last peer = %+v", got[4])
	}
	for _, peer := range got {
		if peer.Addresses == nil {
			t.Fatalf("peer %q has nil addresses", peer.Hostname)
		}
	}
}

func TestBuildStatusFromLocalMapsContractFields(t *testing.T) {
	derpMap := &tailcfg.DERPMap{
		Regions: map[int]*tailcfg.DERPRegion{
			1: {RegionID: 1, RegionCode: "lax", RegionName: "Los Angeles"},
		},
	}
	status := &ipnstate.Status{
		BackendState:   "Running",
		AuthURL:        "https://login.example/abc",
		MagicDNSSuffix: "tail.example.ts.net",
		TailscaleIPs: []netip.Addr{
			netip.MustParseAddr("100.64.0.1"),
			netip.MustParseAddr("fd7a:115c:a1e0::1"),
		},
		Health: []string{"warning one"},
		Self:   &ipnstate.PeerStatus{HostName: "live-host"},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			testNodeKey(): {
				HostName:      "peer",
				Online:        true,
				Relay:         "lax",
				PrimaryRoutes: routesView(netip.MustParsePrefix("10.50.0.1/24")),
				TailscaleIPs:  []netip.Addr{netip.MustParseAddr("100.64.0.2")},
				CurAddr:       "198.51.100.2:41641",
			},
		},
	}
	cfg := config.Default()
	cfg.Hostname = "config-host"

	got := buildStatusFromLocal(cfg, status, derpMap)
	if got.BackendState != "Running" || got.AuthURL != status.AuthURL {
		t.Fatalf("status backend/auth = %+v", got)
	}
	if got.Hostname != "live-host" {
		t.Fatalf("Hostname = %q, want live-host", got.Hostname)
	}
	if !reflect.DeepEqual(got.Addresses, []string{"100.64.0.1", "fd7a:115c:a1e0::1"}) {
		t.Fatalf("Addresses = %v", got.Addresses)
	}
	if got.MagicDNSSuffix != "tail.example.ts.net" {
		t.Fatalf("MagicDNSSuffix = %q", got.MagicDNSSuffix)
	}
	if !reflect.DeepEqual(got.Health, []string{"warning one"}) {
		t.Fatalf("Health = %v", got.Health)
	}
	if !reflect.DeepEqual(got.Routes, []string{"10.50.0.0/24"}) {
		t.Fatalf("Routes = %v", got.Routes)
	}
	if len(got.Peers) != 1 || got.Peers[0].RelayName != "Los Angeles" {
		t.Fatalf("Peers = %+v", got.Peers)
	}

	status.Self = nil
	got = buildStatusFromLocal(cfg, status, derpMap)
	if got.Hostname != "config-host" {
		t.Fatalf("Hostname fallback = %q, want config-host", got.Hostname)
	}
	if got.Addresses == nil || got.Health == nil || got.Routes == nil || got.Peers == nil {
		t.Fatalf("status slices must be non-nil: %+v", got)
	}
}

func TestBuildPrefsRouteAllAndClearExitNode(t *testing.T) {
	cfg := config.Default()
	cfg.AcceptRoutes = true
	cfg.ExitNodeAllowLANAccess = false
	cfg.ExitNode = ""

	mp, err := BuildPrefs(cfg, &ipnstate.Status{BackendState: "Running"})
	if err != nil {
		t.Fatalf("BuildPrefs(clear) = %v", err)
	}
	if !mp.RouteAllSet || !mp.RouteAll {
		t.Fatalf("RouteAll mask/value = %v/%v, want true/true", mp.RouteAllSet, mp.RouteAll)
	}
	if !mp.ExitNodeAllowLANAccessSet || mp.ExitNodeAllowLANAccess {
		t.Fatalf("ExitNodeAllowLANAccess mask/value = %v/%v, want true/false", mp.ExitNodeAllowLANAccessSet, mp.ExitNodeAllowLANAccess)
	}
	if !mp.ExitNodeIDSet || mp.ExitNodeID != "" {
		t.Fatalf("ExitNodeID mask/value = %v/%q, want explicit empty", mp.ExitNodeIDSet, mp.ExitNodeID)
	}
	if !mp.ExitNodeIPSet || mp.ExitNodeIP.IsValid() {
		t.Fatalf("ExitNodeIP mask/value = %v/%v, want explicit zero", mp.ExitNodeIPSet, mp.ExitNodeIP)
	}
	if !mp.AutoExitNodeSet || mp.AutoExitNode != "" {
		t.Fatalf("AutoExitNode mask/value = %v/%q, want explicit empty", mp.AutoExitNodeSet, mp.AutoExitNode)
	}
}

func TestBuildPrefsAutoExitNode(t *testing.T) {
	cfg := config.Default()
	cfg.ExitNode = "auto:any"
	mp, err := BuildPrefs(cfg, &ipnstate.Status{BackendState: "Running"})
	if err != nil {
		t.Fatalf("BuildPrefs(auto:any) = %v", err)
	}
	if !mp.AutoExitNodeSet || mp.AutoExitNode != ipn.AnyExitNode {
		t.Fatalf("AutoExitNode mask/value = %v/%q, want true/%q", mp.AutoExitNodeSet, mp.AutoExitNode, ipn.AnyExitNode)
	}
	if !mp.ExitNodeIPSet || mp.ExitNodeIP.IsValid() || !mp.ExitNodeIDSet || mp.ExitNodeID != "" {
		t.Fatalf("auto exit node did not explicitly clear peer fields: %+v", mp)
	}
}

func TestBuildPrefsExitNodeByNameAndIP(t *testing.T) {
	exitIP := netip.MustParseAddr("100.64.0.9")
	status := &ipnstate.Status{
		BackendState: "Running",
		TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.1")},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			testNodeKey(): {
				HostName:       "exit-peer",
				DNSName:        "exit-peer.tail.example.ts.net.",
				TailscaleIPs:   []netip.Addr{exitIP},
				ExitNodeOption: true,
			},
		},
		MagicDNSSuffix: "tail.example.ts.net",
	}
	for _, value := range []string{"exit-peer", "100.64.0.9"} {
		cfg := config.Default()
		cfg.ExitNode = value
		mp, err := BuildPrefs(cfg, status)
		if err != nil {
			t.Fatalf("BuildPrefs(%q) = %v", value, err)
		}
		if !mp.ExitNodeIPSet || mp.ExitNodeIP != exitIP {
			t.Fatalf("BuildPrefs(%q) ExitNodeIP = %v/%v, want %v", value, mp.ExitNodeIPSet, mp.ExitNodeIP, exitIP)
		}
		if !mp.AutoExitNodeSet || mp.AutoExitNode != "" {
			t.Fatalf("BuildPrefs(%q) AutoExitNode not explicitly cleared: %+v", value, mp)
		}
		if !mp.ExitNodeIDSet || mp.ExitNodeID != "" {
			t.Fatalf("BuildPrefs(%q) ExitNodeID not explicitly cleared: %+v", value, mp)
		}
	}
}

func TestBuildPrefsRejectsInvalidExitNode(t *testing.T) {
	status := &ipnstate.Status{
		BackendState: "Running",
		TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.1")},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			testNodeKey(): {
				HostName:       "ordinary-peer",
				TailscaleIPs:   []netip.Addr{netip.MustParseAddr("100.64.0.8")},
				ExitNodeOption: false,
			},
		},
	}
	for _, value := range []string{"auto:", "missing-peer", "ordinary-peer", "100.64.0.99"} {
		cfg := config.Default()
		cfg.ExitNode = value
		if _, err := BuildPrefs(cfg, status); err == nil {
			t.Errorf("BuildPrefs(%q) = nil, want error", value)
		}
	}
}

func TestContractStateMapping(t *testing.T) {
	tests := map[string]string{
		"Running":          StateRunning,
		"NeedsLogin":       StateNeedsLogin,
		"NeedsMachineAuth": StateNeedsApproval,
		"Starting":         StateStarting,
		"NoState":          StateStarting,
		"Stopped":          StateStopped,
		"":                 StateStarting,
	}
	for backend, want := range tests {
		if got := contractState(backend); got != want {
			t.Errorf("contractState(%q) = %q, want %q", backend, got, want)
		}
	}
	if got := contractState("WeirdState"); !strings.Contains(got, "failed") && got != StateStarting {
		t.Errorf("contractState(WeirdState) = %q, want failed or starting", got)
	}
}
