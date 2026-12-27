package runtime

import (
	"context"
	"encoding/json"
	"log"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"
	"github.com/metacubex/tailscale/types/key"

	"github.com/Gitidmask/tailnet/core/internal/bind"
	"github.com/Gitidmask/tailnet/core/internal/config"
)

func decodeMap(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() = %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(%s) = %v", raw, err)
	}
	return decoded
}

func TestP1PeerStatusContractFields(t *testing.T) {
	lastSeen := time.Date(2026, 2, 3, 4, 5, 6, 0, time.FixedZone("UTC+8", 8*60*60))
	peers := map[key.NodePublic]*ipnstate.PeerStatus{
		testNodeKey(): {
			ID:             tailcfg.StableNodeID("node-123"),
			HostName:       "peer-one",
			Online:         true,
			Active:         true,
			ExitNodeOption: true,
			ExitNode:       true,
			RxBytes:        1234,
			TxBytes:        5678,
			LastSeen:       lastSeen,
			TailscaleIPs:   []netip.Addr{netip.MustParseAddr("100.64.0.2")},
			CurAddr:        "198.51.100.2:41641",
		},
		key.NewNode().Public(): {
			ID:       tailcfg.StableNodeID("node-zero"),
			HostName: "peer-zero",
			Online:   false,
		},
	}

	got := buildPeers(peers, nil)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]map[string]any, len(items))
	for _, item := range items {
		id, _ := item["id"].(string)
		if id == "" {
			t.Fatalf("peer JSON is missing non-empty id: %#v", item)
		}
		byID[id] = item
	}
	peer, ok := byID["node-123"]
	if !ok {
		t.Fatalf("peers JSON missing node-123: %#v", items)
	}
	if peer["exitNodeOption"] != true || peer["exitNode"] != true ||
		peer["rxBytes"] != float64(1234) || peer["txBytes"] != float64(5678) {
		t.Fatalf("peer fields = %#v", peer)
	}
	wantLastSeen := lastSeen.UTC().Format(time.RFC3339)
	if peer["lastSeen"] != wantLastSeen {
		t.Fatalf("peer lastSeen = %#v, want %q", peer["lastSeen"], wantLastSeen)
	}
	zero, ok := byID["node-zero"]
	if !ok {
		t.Fatalf("peers JSON missing node-zero: %#v", items)
	}
	if gotLastSeen, exists := zero["lastSeen"]; !exists || gotLastSeen != "" {
		t.Fatalf("zero peer lastSeen = %#v (exists=%v), want empty string", gotLastSeen, exists)
	}
}

func TestP1StatusIncludesExitNodeForwardsAndProxyProtocols(t *testing.T) {
	cfg := config.Default()
	if err := json.Unmarshal([]byte(`{
		"exitNode":"peer-a",
		"forwards":[
			{"listen":"127.0.0.1:5432","target":"db.tailnet:5432"},
			{"listen":"127.0.0.1:5433","target":"db2.tailnet:5433"}
		]
	}`), &cfg); err != nil {
		t.Fatal(err)
	}
	mapped := buildStatusFromLocal(cfg, runningStatus(), nil)
	obj := decodeMap(t, mapped)
	if obj["exitNode"] != "peer-a" {
		t.Fatalf("status exitNode = %#v, want peer-a", obj["exitNode"])
	}
	forwards, ok := obj["forwards"].([]any)
	if !ok || len(forwards) != 2 {
		t.Fatalf("status forwards = %#v, want 2-item array", obj["forwards"])
	}
	first, _ := forwards[0].(map[string]any)
	second, _ := forwards[1].(map[string]any)
	if first["listen"] != "127.0.0.1:5432" || first["target"] != "db.tailnet:5432" ||
		second["listen"] != "127.0.0.1:5433" || second["target"] != "db2.tailnet:5433" {
		t.Fatalf("status forwards order = %#v", forwards)
	}

	unconfigured := config.Default()
	if err := json.Unmarshal([]byte(`{"forwards":[{"listen":"127.0.0.1:6000","target":"peer.tailnet:6000"}]}`), &unconfigured); err != nil {
		t.Fatal(err)
	}
	manager, _ := testManager(t, unconfigured, &fakeLocalClient{status: runningStatus()}, nil, nil, nil, 0)
	status, err := manager.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	statusObj := decodeMap(t, status)
	proxyObj, ok := statusObj["proxy"].(map[string]any)
	if !ok {
		t.Fatalf("status.proxy = %#v, want object", statusObj["proxy"])
	}
	protocols, ok := proxyObj["protocols"].([]any)
	if !ok || len(protocols) != 2 || protocols[0] != "http" || protocols[1] != "socks5" {
		t.Fatalf("status.proxy.protocols = %#v, want [http socks5]", proxyObj["protocols"])
	}
	unconfiguredForwards, ok := statusObj["forwards"].([]any)
	if !ok || len(unconfiguredForwards) != 1 {
		t.Fatalf("unconfigured status.forwards = %#v, want 1 item", statusObj["forwards"])
	}
	item, _ := unconfiguredForwards[0].(map[string]any)
	if item["listen"] != "127.0.0.1:6000" || item["target"] != "peer.tailnet:6000" || item["listening"] != false {
		t.Fatalf("unconfigured forward status = %#v", item)
	}
}

func TestP1ManagerRestartsOnInterfaceIndexChange(t *testing.T) {
	cfg := config.Default()
	cfg.InterfaceName = "Ethernet"
	local := &fakeLocalClient{status: runningStatus()}
	events := &eventLog{}
	proxy := &fakeProxy{events: events}
	var validateCalls atomic.Int32
	validate := func(string) (bind.InterfaceInfo, error) {
		call := validateCalls.Add(1)
		info := validIface()
		if call >= 2 {
			info.Index = 24
		}
		return info, nil
	}
	var mu sync.Mutex
	var indices []int
	factory := func(info bind.InterfaceInfo, _ config.Config, _ string, _ *log.Logger) Backend {
		mu.Lock()
		indices = append(indices, info.Index)
		mu.Unlock()
		return &fakeBackend{local: local, events: events}
	}
	manager, _ := testManager(t, cfg, local, proxy, validate, factory, 15*time.Millisecond)
	ctx := context.Background()
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	defer manager.Stop(ctx)

	waitFor(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(indices) >= 2
	})
	waitFor(t, 2*time.Second, func() bool {
		starts, _ := proxy.counts()
		return starts >= 2
	})

	mu.Lock()
	gotIndices := append([]int(nil), indices...)
	mu.Unlock()
	if len(gotIndices) < 2 || gotIndices[0] != 12 || gotIndices[1] != 24 {
		t.Fatalf("backend interface indices = %v, want [12 24]", gotIndices)
	}
	eventList := events.snapshot()
	starts := 0
	closedOld := false
	stoppedProxy := false
	restarted := false
	for _, event := range eventList {
		switch event {
		case "backend.start":
			starts++
			if starts == 2 {
				restarted = true
			}
		case "backend.close":
			if starts == 1 {
				closedOld = true
			}
		case "proxy.stop":
			if starts == 1 {
				stoppedProxy = true
			}
		}
		if restarted {
			break
		}
	}
	if !restarted || !closedOld || !stoppedProxy {
		t.Fatalf("events = %v, want old backend/proxy stopped before restart", eventList)
	}
}
