//go:build windows

package mobile

import "fmt"

// Windows creates and owns Wintun itself; -1 is the explicit no-host-FD sentinel.
func validateTunFD(fd int) error {
	if fd != -1 { return fmt.Errorf("Windows StartTunnel requires tun fd sentinel -1, got %d", fd) }
	return nil
}
