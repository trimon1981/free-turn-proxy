//go:build !windows

package mobile

import (
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
)

func startPlatformTunnel(parts *tunnelParts, cfg *tunnel.Config, tunFD int) error {
	return parts.backend.Up(cfg, tunFD)
}
