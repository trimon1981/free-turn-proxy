//go:build windows

package vkauth

import (
	"bytes"
	"errors"
	"syscall"
	"unsafe"
)

var sessionDPAPIMagic = []byte("FTVK-DPAPI-1:")

type dataBlob struct {
	size uint32
	data *byte
}

var (
	crypt32 = syscall.NewLazyDLL("crypt32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	cryptProtectData = crypt32.NewProc("CryptProtectData")
	cryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	localFree = kernel32.NewProc("LocalFree")
)

func protectSessionData(plain []byte) ([]byte, error) {
	encrypted, err := dpapi(plain, true)
	if err != nil { return nil, err }
	return append(append([]byte(nil), sessionDPAPIMagic...), encrypted...), nil
}

func unprotectSessionData(stored []byte) ([]byte, error) {
	if !bytes.HasPrefix(stored, sessionDPAPIMagic) {
		// One-time migration path for older plaintext session files.
		return stored, nil
	}
	return dpapi(stored[len(sessionDPAPIMagic):], false)
}

func dpapi(input []byte, protect bool) ([]byte, error) {
	if len(input) == 0 { return nil, errors.New("VK session data is empty") }
	in := dataBlob{size: uint32(len(input)), data: &input[0]}
	var out dataBlob
	proc := cryptUnprotectData
	if protect { proc = cryptProtectData }
	r1, _, callErr := proc.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		1, // CRYPTPROTECT_UI_FORBIDDEN
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, callErr
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.data)))
	if out.data == nil || out.size == 0 {
		return nil, errors.New("DPAPI returned an empty VK session")
	}
	return append([]byte(nil), unsafe.Slice(out.data, int(out.size))...), nil
}
