//go:build windows

package mobile

import "fmt"

// Windows creates and owns Wintun itself; -1 is the explicit no-host-FD sentinel.
// Positive values remain accepted for cross-platform callers/tests and are ignored by openTUN.
func validateTunFD(fd int) error {
	if fd == 0 || fd < -1 { return fmt.Errorf("bad Windows tun fd sentinel %d", fd) }
	return nil
}
