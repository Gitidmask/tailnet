//go:build !windows

package bind

import (
	"net/netip"
	"syscall"
)

func newBindControl(interfaceIndex int, ipv4 netip.Addr, multicast bool) func(network, address string, conn syscall.RawConn) error {
	return func(network, address string, conn syscall.RawConn) error {
		_, _, err := selectFamilies(network)
		return err
	}
}
