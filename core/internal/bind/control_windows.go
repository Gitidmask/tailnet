//go:build windows

package bind

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
)

const (
	ipUnicastIF   = 31
	ipv6UnicastIF = 31
)

func newBindControl(interfaceIndex int) func(network, address string, conn syscall.RawConn) error {
	return func(network, address string, conn syscall.RawConn) error {
		if interfaceIndex <= 0 {
			return errors.New("interface index must be positive")
		}
		if !shouldBindAddress(address) {
			return nil
		}
		want4, want6, err := selectFamilies(network)
		if err != nil {
			return err
		}
		var err4, err6 error
		if err := conn.Control(func(fd uintptr) {
			handle := syscall.Handle(fd)
			if want4 {
				err4 = bind4(handle, interfaceIndex)
			}
			if want6 {
				err6 = bind6(handle, interfaceIndex)
			}
		}); err != nil {
			return fmt.Errorf("configure interface binding: %w", err)
		}
		return resolveBindErrors(network, err4, err6)
	}
}

func bind4(handle syscall.Handle, interfaceIndex int) error {
	var bytes [4]byte
	binary.BigEndian.PutUint32(bytes[:], uint32(interfaceIndex))
	optionValue := int(binary.LittleEndian.Uint32(bytes[:]))
	if err := syscall.SetsockoptInt(handle, syscall.IPPROTO_IP, ipUnicastIF, optionValue); err != nil {
		return fmt.Errorf("bind IPv4 to interface %d: %w", interfaceIndex, err)
	}
	return nil
}

func bind6(handle syscall.Handle, interfaceIndex int) error {
	if err := syscall.SetsockoptInt(handle, syscall.IPPROTO_IPV6, ipv6UnicastIF, interfaceIndex); err != nil {
		return fmt.Errorf("bind IPv6 to interface %d: %w", interfaceIndex, err)
	}
	return nil
}
