//go:build windows

package awg

import (
	"fmt"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

const windowsTUNName = "FreeTurn"

// openTUN creates a native Wintun interface. Windows owns interface creation;
// there is no inherited file descriptor, so tunFD is intentionally ignored.
func openTUN(_ int, mtu int) (tun.Device, error) {
	if mtu < 576 || mtu > 65535 {
		return nil, fmt.Errorf("awg: invalid Windows TUN MTU %d", mtu)
	}
	dev, err := tun.CreateTUN(windowsTUNName, mtu)
	if err != nil {
		return nil, fmt.Errorf("awg: create Wintun interface %q: %w", windowsTUNName, err)
	}
	return dev, nil
}

// CloseTUNFD is a no-op on Windows: this backend creates and owns Wintun itself.
func CloseTUNFD(int) {}
