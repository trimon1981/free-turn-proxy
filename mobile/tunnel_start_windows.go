//go:build windows

package mobile

import (
	"context"
	"fmt"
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
		changed, uplinkErr := manager.RefreshPhysicalInterfaces(ctx)
		if uplinkErr == nil && changed {
			fmt.Println("NETWORK:UPLINK_CHANGED")
			Reconnect()
		}
		if err := manager.CheckHealth(ctx); err == nil {
			return nil
		}
		// A health mismatch may be caused by a removed route. Restore only
		// route entries still tracked as owned by this live manager; DNS,
		// addresses and MTU are never rewritten by this recovery path.
		if repairErr := manager.RepairRoutes(ctx); repairErr == nil {
			return nil
		} else {
			return repairErr
		}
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
