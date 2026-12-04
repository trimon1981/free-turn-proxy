//go:build !windows

package netctl

import "syscall"

func applyPhysicalInterface(string, string, syscall.RawConn) error { return nil }
