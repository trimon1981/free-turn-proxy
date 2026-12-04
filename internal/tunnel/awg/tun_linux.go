//go:build linux

package awg

import (
	"fmt"
	"os"
	"syscall"

	"github.com/amnezia-vpn/amneziawg-go/v3/tun"
)

// openTUN оборачивает готовый дескриптор tun-интерфейса. Создаёт его платформа
// (на Android - VpnService.Builder.establish), потому что для этого нужны её
// разрешения и настройки маршрутизации.
func openTUN(fd int, _ int) (tun.Device, error) {
	if err := syscall.SetNonblock(fd, true); err != nil {
		CloseTUNFD(fd)
		return nil, fmt.Errorf("awg: set tun nonblock: %w", err)
	}
	dev, _, err := tun.CreateUnmonitoredTUNFromFD(fd)
	if err != nil {
		return nil, fmt.Errorf("awg: create tun: %w", err)
	}
	return dev, nil
}

// CloseTUNFD закрывает дескриптор, не дошедший до openTUN.
func CloseTUNFD(fd int) {
	_ = os.NewFile(uintptr(fd), "tun").Close()
}
