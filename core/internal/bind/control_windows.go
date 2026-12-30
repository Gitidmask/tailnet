//go:build windows

package bind

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"syscall"
)

const (
	ipUnicastIF     = 31
	ipv6UnicastIF   = 31
	ipMulticastIF   = 9
	ipv6MulticastIF = 9
)

func newBindControl(interfaceIndex int, ipv4 netip.Addr, multicast bool) func(network, address string, conn syscall.RawConn) error {
	return func(network, address string, conn syscall.RawConn) error {
		if interfaceIndex <= 0 {
			return errors.New("interface index must be positive")
		}
		if !shouldBindAddress(address) {
			return nil
		}
		bindMulticast := multicast && strings.HasPrefix(network, "udp")
		want4, want6, err := selectFamilies(network)
		if err != nil {
			return err
		}
		var err4, err6 error
		if err := conn.Control(func(fd uintptr) {
			handle := syscall.Handle(fd)
			if want4 {
				err4 = bind4(handle, interfaceIndex, ipv4, bindMulticast)
			}
			if want6 {
				err6 = bind6(handle, interfaceIndex, bindMulticast)
			}
		}); err != nil {
			return fmt.Errorf("configure interface binding: %w", err)
		}
		return resolveBindErrors(network, err4, err6)
	}
}

func bind4(handle syscall.Handle, interfaceIndex int, ipv4 netip.Addr, multicast bool) error {
	var bytes [4]byte
	binary.BigEndian.PutUint32(bytes[:], uint32(interfaceIndex))
	optionValue := int(binary.LittleEndian.Uint32(bytes[:]))
	if err := syscall.SetsockoptInt(handle, syscall.IPPROTO_IP, ipUnicastIF, optionValue); err != nil {
		return fmt.Errorf("bind IPv4 to interface %d: %w", interfaceIndex, err)
	}
	if multicast {
		if !ipv4.IsValid() || !ipv4.Is4() {
			return fmt.Errorf("bind IPv4 multicast to interface %d: no IPv4 address", interfaceIndex)
		}
		if err := syscall.SetsockoptInet4Addr(handle, syscall.IPPROTO_IP, ipMulticastIF, ipv4.As4()); err != nil {
			return fmt.Errorf("bind IPv4 multicast to interface %d: %w", interfaceIndex, err)
		}
	}
	return nil
}

func bind6(handle syscall.Handle, interfaceIndex int, multicast bool) error {
	if err := syscall.SetsockoptInt(handle, syscall.IPPROTO_IPV6, ipv6UnicastIF, interfaceIndex); err != nil {
		return fmt.Errorf("bind IPv6 to interface %d: %w", interfaceIndex, err)
	}
	if multicast {
		if err := syscall.SetsockoptInt(handle, syscall.IPPROTO_IPV6, ipv6MulticastIF, interfaceIndex); err != nil {
			return fmt.Errorf("bind IPv6 multicast to interface %d: %w", interfaceIndex, err)
		}
	}
	return nil
}
