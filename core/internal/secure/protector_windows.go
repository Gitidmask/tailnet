//go:build windows

package secure

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var dpapiEntropy = []byte("tailnet-dpapi-v1")

type dpapiProtector struct{}

func defaultProtector() Protector {
	return dpapiProtector{}
}

func (dpapiProtector) Protect(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("cannot protect empty data")
	}
	input := windows.DataBlob{Size: uint32(len(plaintext)), Data: &plaintext[0]}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	description, err := windows.UTF16PtrFromString("tailnet")
	if err != nil {
		return nil, fmt.Errorf("encode DPAPI description: %w", err)
	}
	var output windows.DataBlob
	if err := windows.CryptProtectData(
		&input,
		description,
		&entropy,
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&output,
	); err != nil {
		return nil, fmt.Errorf("DPAPI protect: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	protected := append([]byte(nil), unsafe.Slice(output.Data, output.Size)...)
	return protected, nil
}

func (dpapiProtector) Unprotect(protected []byte) ([]byte, error) {
	if len(protected) == 0 {
		return nil, errors.New("cannot unprotect empty data")
	}
	input := windows.DataBlob{Size: uint32(len(protected)), Data: &protected[0]}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	var output windows.DataBlob
	if err := windows.CryptUnprotectData(
		&input,
		nil,
		&entropy,
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&output,
	); err != nil {
		return nil, fmt.Errorf("DPAPI unprotect: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	plaintext := append([]byte(nil), unsafe.Slice(output.Data, output.Size)...)
	return plaintext, nil
}
