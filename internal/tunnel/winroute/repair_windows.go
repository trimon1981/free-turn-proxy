//go:build windows

package winroute

import (
    "context"
    "fmt"
    "net/netip"
)

// RepairOwnedRoutes restores only routes that this adapter successfully added
// earlier in the current process. It never replaces a route found in the
// ActiveStore and never guesses ownership after a restart.
func (w *WindowsAdapter) RepairOwnedRoutes(ctx context.Context, plan Plan) error {
    w.mu.Lock()
    defer w.mu.Unlock()
    var first error
    for _, prefix := range plan.EndpointRoutes {
        route, owned := w.endpointRoutes[prefix]
        if !owned { continue }
        if err := w.ensureRoute(ctx, prefix, route.InterfaceIndex, route.NextHop); err != nil && first == nil {
            first = fmt.Errorf("restore owned endpoint route %s: %w", prefix, err)
        }
    }
    for _, prefix := range plan.TunnelRoutes {
        index, owned := w.tunnelRoutes[prefix]
        if !owned { continue }
        nextHop := "0.0.0.0"
        if prefix.Addr().Is6() { nextHop = "::" }
        if err := w.ensureRoute(ctx, prefix, index, nextHop); err != nil && first == nil {
            first = fmt.Errorf("restore owned tunnel route %s: %w", prefix, err)
        }
    }
    return first
}

func (w *WindowsAdapter) ensureRoute(ctx context.Context, prefix netip.Prefix, index int, nextHop string) error {
    if !prefix.IsValid() || index <= 0 { return fmt.Errorf("invalid saved route ownership") }
    script := fmt.Sprintf("$a=Get-NetAdapter -Name %s -ErrorAction SilentlyContinue; if (!$a -or $a.Status -ne 'Up') { throw 'FreeTurn adapter is not Up; refusing route recovery' }; $r=@(Get-NetRoute -DestinationPrefix %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue); if ($r.Count -gt 0) { if (@($r | Where-Object { $_.InterfaceIndex -eq %d -and $_.NextHop -eq %s }).Count -gt 0) { exit 0 }; throw 'A route with this prefix now exists outside FreeTurn ownership; refusing to overwrite it' }; New-NetRoute -DestinationPrefix %s -InterfaceIndex %d -NextHop %s -PolicyStore ActiveStore | Out-Null",
        psQuote(w.Alias), psQuote(prefix.String()), index, psQuote(nextHop), psQuote(prefix.String()), index, psQuote(nextHop))
    _, err := w.command(ctx, script)
    return err
}
