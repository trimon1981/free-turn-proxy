//go:build windows

package winroute

import (
	"context"
	"net/netip"
	"strings"
	"testing"
)

func TestVerifyPlanReportsHealthyNetworkState(t *testing.T) {
	var script string
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, got string) ([]byte, error) {
		script = got
		return []byte(`{"adapter":true,"mtu":true,"dns":true,"addresses":true,"routes":true}`), nil
	}
	plan := Plan{
		MTU: 1380,
		DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1")},
		Addresses: []netip.Prefix{netip.MustParsePrefix("10.0.0.2/32")},
		TunnelRoutes: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1")},
		EndpointRoutes: []netip.Prefix{netip.MustParsePrefix("203.0.113.8/32")},
	}
	if err := adapter.VerifyPlan(context.Background(), plan); err != nil { t.Fatalf("VerifyPlan: %v", err) }
	for _, want := range []string{"Get-NetAdapter -Name 'FreeTurn'", "'1.1.1.1'", "'10.0.0.2/32'", "'0.0.0.0/1'", "'203.0.113.8/32'", "-eq 1380"} {
		if !strings.Contains(script, want) { t.Fatalf("health query missing %q: %s", want, script) }
	}
}

func TestVerifyPlanReportsNetworkDrift(t *testing.T) {
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(context.Context, string) ([]byte, error) {
		return []byte(`{"adapter":true,"mtu":false,"dns":true,"addresses":false,"routes":true}`), nil
	}
	err = adapter.VerifyPlan(context.Background(), Plan{MTU: 1380})
	if err == nil || !strings.Contains(err.Error(), "MTU") || !strings.Contains(err.Error(), "addresses") {
		t.Fatalf("expected MTU and address drift, got %v", err)
	}
}
