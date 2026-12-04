//go:build windows

package winroute

import (
    "context"
    "net/netip"
    "strings"
    "testing"
)

func TestRepairOwnedRoutesTouchesOnlyPreviouslyOwnedEntries(t *testing.T) {
    adapter, err := NewWindowsAdapter("FreeTurn")
    if err != nil { t.Fatal(err) }
    endpoint := netip.MustParsePrefix("203.0.113.4/32")
    tunnel := netip.MustParsePrefix("0.0.0.0/1")
    adapter.endpointRoutes[endpoint] = physicalRoute{InterfaceIndex: 7, NextHop: "192.0.2.1"}
    adapter.tunnelRoutes[tunnel] = 42
    var scripts []string
    adapter.run = func(_ context.Context, script string) ([]byte, error) {
        scripts = append(scripts, script)
        return []byte(""), nil
    }
    plan := Plan{
        EndpointRoutes: []netip.Prefix{endpoint, netip.MustParsePrefix("198.51.100.9/32")},
        TunnelRoutes: []netip.Prefix{tunnel, netip.MustParsePrefix("128.0.0.0/1")},
    }
    if err := adapter.RepairOwnedRoutes(context.Background(), plan); err != nil {
        t.Fatalf("RepairOwnedRoutes: %v", err)
    }
    if len(scripts) != 2 { t.Fatalf("expected only two owned routes to be checked, got %d", len(scripts)) }
    joined := strings.Join(scripts, "\n")
    for _, want := range []string{"203.0.113.4/32", "198.51.100.9/32", "InterfaceIndex -eq 7", "192.0.2.1", "0.0.0.0/1", "InterfaceIndex 42", "refusing to overwrite"} {
        if !strings.Contains(strings.ToLower(joined), strings.ToLower(want)) {
            t.Fatalf("repair scripts missing %q: %s", want, joined)
        }
    }
    if strings.Contains(joined, "198.51.100.9/32") || strings.Contains(joined, "128.0.0.0/1") {
        t.Fatalf("repair attempted to claim a route not owned by this adapter: %s", joined)
    }
}
