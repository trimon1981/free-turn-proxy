//go:build windows

package winroute

import (
    "context"
    "net/netip"
    "strings"
    "testing"
)

func TestRefreshOwnedEndpointRoutesUsesCurrentPhysicalPath(t *testing.T) {
    adapter, err := NewWindowsAdapter("FreeTurn")
    if err != nil { t.Fatal(err) }
    prefix := netip.MustParsePrefix("203.0.113.4/32")
    adapter.endpointRoutes[prefix] = physicalRoute{InterfaceIndex: 7, NextHop: "192.0.2.1"}
    var scripts []string
    adapter.run = func(_ context.Context, script string) ([]byte, error) {
        scripts = append(scripts, script)
        if strings.Contains(script, "Find-NetRoute") {
            return []byte(`{"InterfaceIndex":9,"NextHop":"192.0.2.254"}`), nil
        }
        return []byte(""), nil
    }
    if err := adapter.RefreshOwnedEndpointRoutes(context.Background()); err != nil {
        t.Fatalf("RefreshOwnedEndpointRoutes: %v", err)
    }
    if got := adapter.endpointRoutes[prefix]; got.InterfaceIndex != 9 || got.NextHop != "192.0.2.254" {
        t.Fatalf("endpoint route was not repinned: %+v", got)
    }
    joined := strings.Join(scripts, "\n")
    for _, want := range []string{"Remove-NetRoute", "Find-NetRoute", "New-NetRoute", "InterfaceIndex 9", "192.0.2.254"} {
        if !strings.Contains(joined, want) { t.Fatalf("expected %q in scripts: %s", want, joined) }
    }
}

func TestRefreshOwnedEndpointRoutesDoesNotInventOwnership(t *testing.T) {
    adapter, err := NewWindowsAdapter("FreeTurn")
    if err != nil { t.Fatal(err) }
    called := false
    adapter.run = func(context.Context, string) ([]byte, error) { called = true; return nil, nil }
    if err := adapter.RefreshOwnedEndpointRoutes(context.Background()); err != nil { t.Fatal(err) }
    if called { t.Fatal("no owned endpoints should cause no host command") }
}

