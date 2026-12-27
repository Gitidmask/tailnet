package runtime

import (
	"math"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/metacubex/tailscale/ipn/ipnstate"
	"github.com/metacubex/tailscale/tailcfg"
	"github.com/metacubex/tailscale/types/key"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

var (
	tailscaleV4 = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

func latencyMilliseconds(seconds float64) int {
	if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 1
	}
	scaled := seconds * 1000
	if math.IsInf(scaled, 0) || scaled >= float64(math.MaxInt) {
		return math.MaxInt
	}
	rounded := int(math.Round(scaled))
	if rounded < 1 {
		return 1
	}
	return rounded
}

func relayName(derpMap *tailcfg.DERPMap, code string) string {
	code = strings.TrimSpace(code)
	if derpMap == nil || code == "" {
		return ""
	}
	ids := derpMap.RegionIDs()
	sort.Ints(ids)
	for _, id := range ids {
		region := derpMap.Regions[id]
		if region == nil || !strings.EqualFold(strings.TrimSpace(region.RegionCode), code) {
			continue
		}
		name := strings.TrimSpace(region.RegionName)
		if strings.EqualFold(name, code) {
			return ""
		}
		return name
	}
	return ""
}

func collectRoutes(peers map[key.NodePublic]*ipnstate.PeerStatus) []string {
	seen := make(map[string]struct{})
	for _, peer := range peers {
		if peer == nil || peer.PrimaryRoutes == nil || peer.PrimaryRoutes.IsNil() {
			continue
		}
		for _, prefix := range peer.PrimaryRoutes.AsSlice() {
			if !routeAllowed(prefix) {
				continue
			}
			seen[prefix.Masked().String()] = struct{}{}
		}
	}
	routes := make([]string, 0, len(seen))
	for route := range seen {
		routes = append(routes, route)
	}
	sort.Strings(routes)
	return routes
}

func routeAllowed(prefix netip.Prefix) bool {
	if !prefix.IsValid() || prefix.Bits() == 0 {
		return false
	}
	addr := prefix.Addr().Unmap()
	if !addr.IsValid() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return false
	}
	if tailscaleV4.Contains(addr) || tailscaleV6.Contains(addr) {
		return false
	}
	return true
}

func buildPeers(peers map[key.NodePublic]*ipnstate.PeerStatus, derpMap *tailcfg.DERPMap) []Peer {
	result := make([]Peer, 0, len(peers))
	for _, peer := range peers {
		if peer == nil {
			continue
		}
		hostname := strings.TrimSpace(peer.HostName)
		if hostname == "" {
			hostname = strings.TrimSuffix(peer.DNSName, ".")
		}
		addresses := make([]string, 0, len(peer.TailscaleIPs))
		for _, addr := range peer.TailscaleIPs {
			if addr.IsValid() {
				addresses = append(addresses, addr.String())
			}
		}
		if hostname == "" && len(addresses) > 0 {
			hostname = addresses[0]
		}
		relay := strings.TrimSpace(peer.Relay)
		result = append(result, Peer{
			ID:             string(peer.ID),
			Hostname:       hostname,
			OS:             peer.OS,
			Online:         peer.Online,
			Active:         peer.Active,
			Direct:         peer.CurAddr != "",
			PeerRelay:      peer.PeerRelay,
			Relay:          relay,
			RelayName:      relayName(derpMap, relay),
			ExitNodeOption: peer.ExitNodeOption,
			ExitNode:       peer.ExitNode,
			RxBytes:        peer.RxBytes,
			TxBytes:        peer.TxBytes,
			LastSeen:       formatLastSeen(peer.LastSeen),
			Addresses:      addresses,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		if left.Online != right.Online {
			return left.Online
		}
		leftName := strings.ToLower(left.Hostname)
		rightName := strings.ToLower(right.Hostname)
		if leftName != rightName {
			return leftName < rightName
		}
		if left.Relay != right.Relay {
			return left.Relay < right.Relay
		}
		if left.Hostname != right.Hostname {
			return left.Hostname < right.Hostname
		}
		leftAddr, rightAddr := "", ""
		if len(left.Addresses) > 0 {
			leftAddr = left.Addresses[0]
		}
		if len(right.Addresses) > 0 {
			rightAddr = right.Addresses[0]
		}
		return leftAddr < rightAddr
	})
	return result
}

func buildStatusFromLocal(cfg config.Config, status *ipnstate.Status, derpMap *tailcfg.DERPMap) Status {
	result := Status{
		Addresses: []string{},
		Health:    []string{},
		Routes:    []string{},
		Peers:     []Peer{},
		ExitNode:  cfg.ExitNode,
		Forwards:  baseForwardStatuses(cfg.Forwards),
		Config:    cfg,
	}
	if status == nil {
		result.Hostname = cfg.Hostname
		return result
	}
	result.BackendState = status.BackendState
	result.AuthURL = status.AuthURL
	result.MagicDNSSuffix = status.MagicDNSSuffix
	if result.MagicDNSSuffix == "" && status.CurrentTailnet != nil {
		result.MagicDNSSuffix = status.CurrentTailnet.MagicDNSSuffix
	}
	result.Hostname = cfg.Hostname
	if status.Self != nil && strings.TrimSpace(status.Self.HostName) != "" {
		result.Hostname = strings.TrimSpace(status.Self.HostName)
	}
	for _, addr := range status.TailscaleIPs {
		if addr.IsValid() {
			result.Addresses = append(result.Addresses, addr.String())
		}
	}
	result.Health = append(result.Health, status.Health...)
	result.Routes = collectRoutes(status.Peer)
	result.Peers = buildPeers(status.Peer, derpMap)
	return result
}

func formatLastSeen(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func baseForwardStatuses(rules []config.Forward) []ForwardStatus {
	statuses := make([]ForwardStatus, 0, len(rules))
	for _, rule := range rules {
		statuses = append(statuses, ForwardStatus{
			Listen: rule.Listen,
			Target: rule.Target,
		})
	}
	return statuses
}

func contractState(backendState string) string {
	switch backendState {
	case "Running":
		return StateRunning
	case "NeedsLogin":
		return StateNeedsLogin
	case "NeedsMachineAuth":
		return StateNeedsApproval
	case "Starting", "NoState", "":
		return StateStarting
	case "Stopped":
		return StateStopped
	default:
		return StateFailed
	}
}

func joinNonEmpty(values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		parts = append(parts, value)
	}
	return strings.Join(parts, "; ")
}
