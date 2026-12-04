//go:build windows

package winroute

import (
    "context"
    "fmt"
    "net/netip"
)

// RefreshOwnedEndpointRoutes repins only endpoint host routes created by this
// adapter to the currently preferred physical uplink. It preserves the old
// route if resolving or installing the replacement fails.
func (w *WindowsAdapter) RefreshOwnedEndpointRoutes(ctx context.Context) error {
    w.mu.Lock()
    owned := make(map[netip.Prefix]physicalRoute, len(w.endpointRoutes))
    for prefix, route := range w.endpointRoutes { owned[prefix] = route }
    w.mu.Unlock()

    for prefix, previous := range owned {
        if err := w.RemoveEndpointRoute(ctx, prefix); err != nil {
            return fmt.Errorf("remove stale endpoint route %s: %w", prefix, err)
        }
        if err := w.AddEndpointRoute(ctx, prefix); err != nil {
            restore := w.restoreEndpointRoute(ctx, prefix, previous)
            if restore != nil {
                return fmt.Errorf("repin endpoint route %s: %w (previous route restore failed: %v)", prefix, err, restore)
            }
            return fmt.Errorf("repin endpoint route %s: %w (previous route restored)", prefix, err)
        }
    }
    return nil
}

func (w *WindowsAdapter) restoreEndpointRoute(ctx context.Context, prefix netip.Prefix, route physicalRoute) error {
    script := fmt.Sprintf("$a=Get-NetAdapter -Name %s -ErrorAction SilentlyContinue; if (!$a -or $a.Status -ne 'Up') { throw 'FreeTurn adapter is not Up' }; $existing=Get-NetRoute -DestinationPrefix %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue; if ($existing) { throw 'Refusing to overwrite a route created by another owner' }; New-NetRoute -DestinationPrefix %s -InterfaceIndex %d -NextHop %s -PolicyStore ActiveStore | Out-Null",
        psQuote(w.Alias), psQuote(prefix.String()), psQuote(prefix.String()), route.InterfaceIndex, psQuote(route.NextHop))
    if _, err := w.command(ctx, script); err != nil { return err }
    w.mu.Lock()
    w.endpointRoutes[prefix] = route
    w.mu.Unlock()
    return nil
}
