//go:build !linux && !windows

package awg

import (
	"errors"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

// openTUN доступен только на платформах, где TUN создаётся платформой.
func openTUN(int, int) (tun.Device, error) {
	return nil, errors.New("awg: tun from fd is supported on linux/android only")
}

// CloseTUNFD - no-op: сюда дескриптор попасть не может.
func CloseTUNFD(int) {}
