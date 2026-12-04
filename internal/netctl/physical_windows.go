//go:build windows

package netctl

import (
	"fmt"
	"net"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	ipUnicastIf   = 31
	ipv6UnicastIf = 31
)

// applyPhysicalInterface pins outbound IP sockets to the preselected physical
// adapter. Empty listen addresses and loopback connections are intentionally
// untouched so local proxy and DNS-forwarder traffic keeps working.
func applyPhysicalInterface(network, address string, raw syscall.RawConn) error {
	if address == "" || strings.HasPrefix(strings.ToLower(address), "localhost:") {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip != nil && ip.IsLoopback() {
		return nil
	}

	v4, v6 := physicalInterfaceIndices()
	var level, option int
	var index uint32
	switch {
	case strings.HasSuffix(network, "4") || (ip != nil && ip.To4() != nil):
		index, level, option = v4, windows.IPPROTO_IP, ipUnicastIf
	case strings.HasSuffix(network, "6") || (ip != nil && ip.To4() == nil):
		index, level, option = v6, windows.IPPROTO_IPV6, ipv6UnicastIf
	default:
		// A hostname should have been resolved before Control is invoked. If
		// the family is still ambiguous, do not guess and risk breaking it.
		return nil
	}
	if index == 0 {
		return nil
	}

	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		// Windows expects the IPv4 interface index in network byte order.
		value := int(index)
		if level == windows.IPPROTO_IP {
			value = int((index>>24)&0xff | (index>>8)&0xff00 | (index<<8)&0xff0000 | (index<<24)&0xff000000)
		}
		socketErr = windows.SetsockoptInt(windows.Handle(fd), level, option, value)
	}); err != nil {
		return fmt.Errorf("netctl: access socket for physical interface binding: %w", err)
	}
	if socketErr != nil {
		return fmt.Errorf("netctl: bind outbound socket to physical interface (index %d): %w", index, socketErr)
	}
	return nil
}
