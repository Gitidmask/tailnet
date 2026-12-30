package bind

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

type InterfaceInfo struct {
	Name      string   `json:"name"`
	Index     int      `json:"index"`
	Addresses []string `json:"addresses"`
	Up        bool     `json:"up"`
	Loopback  bool     `json:"loopback"`
	Default   bool     `json:"default"`
}

func ListInterfaces() ([]InterfaceInfo, error) {
	rawInterfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	defaultIndex := defaultInterfaceIndex()
	interfaces := make([]InterfaceInfo, 0, len(rawInterfaces))
	for _, raw := range rawInterfaces {
		addresses, err := interfaceAddresses(raw)
		if err != nil {
			return nil, fmt.Errorf("list addresses for interface %q: %w", raw.Name, err)
		}
		interfaces = append(interfaces, InterfaceInfo{
			Name:      raw.Name,
			Index:     raw.Index,
			Addresses: addresses,
			Up:        raw.Flags&net.FlagUp != 0,
			Loopback:  raw.Flags&net.FlagLoopback != 0,
			Default:   defaultIndex > 0 && raw.Index == defaultIndex,
		})
	}
	sortInterfaces(interfaces)
	return interfaces, nil
}

func Validate(name string) (InterfaceInfo, error) {
	if name == "" || strings.TrimSpace(name) != name {
		return InterfaceInfo{}, errors.New("interface name is empty or has surrounding whitespace")
	}
	raw, err := net.InterfaceByName(name)
	if err != nil {
		return InterfaceInfo{}, fmt.Errorf("interface %q is unavailable: %w", name, err)
	}
	addresses, err := interfaceAddresses(*raw)
	if err != nil {
		return InterfaceInfo{}, fmt.Errorf("list addresses for interface %q: %w", name, err)
	}
	defaultIndex := defaultInterfaceIndex()
	info := InterfaceInfo{
		Name:      raw.Name,
		Index:     raw.Index,
		Addresses: addresses,
		Up:        raw.Flags&net.FlagUp != 0,
		Loopback:  raw.Flags&net.FlagLoopback != 0,
		Default:   defaultIndex > 0 && raw.Index == defaultIndex,
	}
	if err := validateInfo(info); err != nil {
		return InterfaceInfo{}, err
	}
	return info, nil
}

func interfaceAddresses(raw net.Interface) ([]string, error) {
	rawAddrs, err := raw.Addrs()
	if err != nil {
		return nil, err
	}
	addresses := make([]string, 0, len(rawAddrs))
	for _, rawAddr := range rawAddrs {
		switch addr := rawAddr.(type) {
		case *net.IPNet:
			if addr == nil || addr.IP == nil {
				continue
			}
			ip := addr.IP
			ones, bits := addr.Mask.Size()
			if bits == 0 || ones < 0 {
				addresses = append(addresses, ip.String())
				continue
			}
			addresses = append(addresses, ip.String()+"/"+strconv.Itoa(ones))
		case *net.IPAddr:
			if addr == nil || addr.IP == nil {
				continue
			}
			addresses = append(addresses, addr.String())
		default:
			if text := rawAddr.String(); text != "" {
				addresses = append(addresses, text)
			}
		}
	}
	sort.Strings(addresses)
	return addresses, nil
}

func sortInterfaces(interfaces []InterfaceInfo) {
	sort.SliceStable(interfaces, func(i, j int) bool {
		return interfaceLess(interfaces[i], interfaces[j])
	})
}

func validateInfo(info InterfaceInfo) error {
	if !info.Up {
		return fmt.Errorf("interface %q is not up", info.Name)
	}
	if info.Loopback {
		return fmt.Errorf("interface %q is a loopback interface", info.Name)
	}
	if info.Index <= 0 {
		return fmt.Errorf("interface %q has an invalid index", info.Name)
	}
	for _, raw := range info.Addresses {
		addr, ok := parseAddress(raw)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() {
			continue
		}
		if addr.IsGlobalUnicast() {
			return nil
		}
	}
	return fmt.Errorf("interface %q has no non-loopback unicast address", info.Name)
}

func parseAddress(raw string) (netip.Addr, bool) {
	if prefix, err := netip.ParsePrefix(raw); err == nil {
		return prefix.Addr(), true
	}
	if addr, err := netip.ParseAddr(raw); err == nil {
		return addr, true
	}
	return netip.Addr{}, false
}

func interfaceLess(left, right InterfaceInfo) bool {
	if left.Loopback != right.Loopback {
		return !left.Loopback
	}
	if left.Up != right.Up {
		return left.Up
	}
	leftName := strings.ToLower(left.Name)
	rightName := strings.ToLower(right.Name)
	if leftName != rightName {
		return leftName < rightName
	}
	if left.Name != right.Name {
		return left.Name < right.Name
	}
	return left.Index < right.Index
}

func selectFamilies(network string) (want4, want6 bool, err error) {
	switch network {
	case "tcp", "udp":
		return true, true, nil
	case "tcp4", "udp4":
		return true, false, nil
	case "tcp6", "udp6":
		return false, true, nil
	default:
		return false, false, fmt.Errorf("unsupported network %q for interface binding", network)
	}
}

func resolveBindErrors(network string, err4, err6 error) error {
	want4, want6, err := selectFamilies(network)
	if err != nil {
		return err
	}
	switch {
	case want4 && want6:
		if err4 == nil || err6 == nil {
			return nil
		}
		return errors.Join(err4, err6)
	case want4:
		return err4
	case want6:
		return err6
	default:
		return fmt.Errorf("unsupported network %q for interface binding", network)
	}
}

func shouldBindAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return true
	}
	if !addr.IsValid() || addr.IsUnspecified() {
		return true
	}
	addr = addr.Unmap()
	return !addr.IsLoopback()
}

func NewDialer(index int) *net.Dialer {
	return &net.Dialer{Control: newBindControl(index, netip.Addr{}, false)}
}

type ListenConfig struct {
	info InterfaceInfo
	lc   net.ListenConfig
	err  error
}

func NewListenConfig(index int) *ListenConfig {
	raw, err := net.InterfaceByIndex(index)
	if err != nil {
		return &ListenConfig{err: fmt.Errorf("interface index %d is unavailable: %w", index, err)}
	}
	addresses, err := interfaceAddresses(*raw)
	if err != nil {
		return &ListenConfig{err: fmt.Errorf("list addresses for interface %q: %w", raw.Name, err)}
	}
	return NewListenConfigForInterface(InterfaceInfo{
		Name:      raw.Name,
		Index:     raw.Index,
		Addresses: addresses,
		Up:        raw.Flags&net.FlagUp != 0,
		Loopback:  raw.Flags&net.FlagLoopback != 0,
	})
}

func NewListenConfigForInterface(info InterfaceInfo) *ListenConfig {
	ipv4, _ := interfaceIPv4(info)
	return &ListenConfig{
		info: info,
		lc:   net.ListenConfig{Control: newBindControl(info.Index, ipv4, true)},
	}
}

func (c *ListenConfig) ListenPacket(ctx context.Context, network, address string) (net.PacketConn, error) {
	if c == nil {
		return nil, errors.New("listen config is nil")
	}
	if c.err != nil {
		return nil, c.err
	}
	if c.info.Index <= 0 {
		return nil, errors.New("interface index must be positive")
	}
	boundAddress, err := packetListenAddress(c.info, network, address)
	if err != nil {
		return nil, err
	}
	return c.lc.ListenPacket(ctx, network, boundAddress)
}

func (c *ListenConfig) Listen(ctx context.Context, network, address string) (net.Listener, error) {
	if c == nil {
		return nil, errors.New("listen config is nil")
	}
	if c.err != nil {
		return nil, c.err
	}
	if c.info.Index <= 0 {
		return nil, errors.New("interface index must be positive")
	}
	boundAddress, err := packetListenAddress(c.info, network, address)
	if err != nil {
		return nil, err
	}
	return c.lc.Listen(ctx, network, boundAddress)
}

func packetListenAddress(info InterfaceInfo, network, address string) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("invalid packet listen address %q: %w", address, err)
	}
	if host == "" {
		return interfaceListenAddress(info, network, port)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		if strings.EqualFold(host, "localhost") {
			return address, nil
		}
		return "", fmt.Errorf("packet listen host %q must be an IP address", host)
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return address, nil
	}
	if addr.IsUnspecified() {
		return interfaceListenAddress(info, network, port)
	}
	if !interfaceHasAddress(info, addr) {
		return "", fmt.Errorf("address %q is not on selected interface %q", host, info.Name)
	}
	return address, nil
}

func interfaceListenAddress(info InterfaceInfo, network, port string) (string, error) {
	want4, want6, err := selectFamilies(network)
	if err != nil {
		return "", err
	}
	if want4 {
		if addr, ok := interfaceIPv4(info); ok {
			return net.JoinHostPort(addr.String(), port), nil
		}
	}
	if want6 {
		if addr, ok := interfaceIPv6(info); ok {
			return net.JoinHostPort(addr.String(), port), nil
		}
	}
	return "", fmt.Errorf("selected interface %q has no address for %s", info.Name, network)
}

func interfaceIPv4(info InterfaceInfo) (netip.Addr, bool) {
	return interfaceAddress(info, true)
}

func interfaceIPv6(info InterfaceInfo) (netip.Addr, bool) {
	return interfaceAddress(info, false)
}

func interfaceAddress(info InterfaceInfo, want4 bool) (netip.Addr, bool) {
	for _, raw := range info.Addresses {
		addr, ok := parseAddress(raw)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.Is4() != want4 || addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
			continue
		}
		if addr.IsGlobalUnicast() {
			return addr, true
		}
	}
	return netip.Addr{}, false
}

func interfaceHasAddress(info InterfaceInfo, target netip.Addr) bool {
	target = target.Unmap().WithZone("")
	for _, raw := range info.Addresses {
		addr, ok := parseAddress(raw)
		if !ok {
			continue
		}
		if addr.Unmap().WithZone("") == target {
			return true
		}
	}
	return false
}
