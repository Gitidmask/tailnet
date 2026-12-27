//go:build !windows

package bind

func defaultInterfaceIndex() int {
	return 0
}
