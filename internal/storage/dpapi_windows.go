//go:build windows

package storage

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	crypt32            = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtect   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect = crypt32.NewProc("CryptUnprotectData")
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procLocalFree      = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	size uint32
	data *byte
}

type DPAPIProtector struct{}

func NewDPAPIProtector() DPAPIProtector { return DPAPIProtector{} }

func (DPAPIProtector) Protect(input []byte) ([]byte, error) {
	return cryptData(input, procCryptProtect)
}

func (DPAPIProtector) Unprotect(input []byte) ([]byte, error) {
	return cryptData(input, procCryptUnprotect)
}

func cryptData(input []byte, procedure *windows.LazyProc) ([]byte, error) {
	if len(input) == 0 {
		return nil, errors.New("DPAPI input is empty")
	}
	in := dataBlob{size: uint32(len(input)), data: &input[0]}
	var out dataBlob
	result, _, callErr := procedure.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0,
		uintptr(windows.CRYPTPROTECT_UI_FORBIDDEN), uintptr(unsafe.Pointer(&out)),
	)
	if result == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return nil, callErr
		}
		return nil, errors.New("DPAPI operation failed")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.data)))
	return append([]byte(nil), unsafe.Slice(out.data, out.size)...), nil
}
