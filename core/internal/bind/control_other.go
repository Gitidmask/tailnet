//go:build !windows

package bind

import "syscall"

func newBindControl(interfaceIndex int) func(network, address string, conn syscall.RawConn) error {
	return func(network, address string, conn syscall.RawConn) error {
		_, _, err := selectFamilies(network)
		return err
	}
}
