//go:build windows

package bind

import "golang.org/x/sys/windows"

func defaultInterfaceIndex() int {
	var index uint32
	destination := &windows.SockaddrInet4{}
	if err := windows.GetBestInterfaceEx(destination, &index); err != nil || index == 0 {
		return 0
	}
	return int(index)
}
