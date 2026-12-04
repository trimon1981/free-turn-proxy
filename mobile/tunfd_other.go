//go:build !windows

package mobile

import "fmt"

func validateTunFD(fd int) error {
	if fd <= 0 { return fmt.Errorf("bad tun fd %d", fd) }
	return nil
}
