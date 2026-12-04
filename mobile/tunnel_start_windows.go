//go:build windows

package mobile

import (
	"context"
	"time"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winvpn"
)

// startPlatformTunnel applies Windows routes/DNS around the exact backend
// already wired to the TURN packet pipe. The manager owns its cleanup lifecycle.
func startPlatformTunnel(parts *tunnelParts, cfg *tunnel.Config, _ int) error {
	manager := winvpn.NewWithBackend(parts.backend)
	parts.platformHealth = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return manager.CheckHealth(ctx)
	}
	parts.platformStop = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return manager.Stop(ctx)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return manager.Start(ctx, cfg)
}
