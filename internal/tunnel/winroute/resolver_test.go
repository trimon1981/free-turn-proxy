package winroute

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
)

type fakeResolver struct {
	ips []netip.Addr
	err error
	calls int
	host string
}

func (r *fakeResolver) LookupNetIP(_ context.Context, network, host string) ([]netip.Addr, error) {
	r.calls++
	r.host = host
	if network != "ip" {
		return nil, errors.New("unexpected network")
	}
	return r.ips, r.err
}

func TestBuildWithResolverPinsAllEndpointAddresses(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "vpn.example.test:51820",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	resolver := &fakeResolver{ips: []netip.Addr{
		netip.MustParseAddr("203.0.113.8"),
		netip.MustParseAddr("2001:db8::8"),
	}}
	plan, err := BuildWithResolver(context.Background(), cfg, resolver)
	if err != nil {
		t.Fatal(err)
	}
	if resolver.calls != 1 || resolver.host != "vpn.example.test" {
		t.Fatalf("resolver calls=%d host=%q", resolver.calls, resolver.host)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("2001:db8::8/128"),
		netip.MustParsePrefix("203.0.113.8/32"),
	}
	if len(plan.EndpointRoutes) != len(want) {
		t.Fatalf("EndpointRoutes=%v, want %v", plan.EndpointRoutes, want)
	}
	for i := range want {
		if plan.EndpointRoutes[i] != want[i] {
			t.Fatalf("EndpointRoutes=%v, want %v", plan.EndpointRoutes, want)
		}
	}
}

func TestBuildWithResolverRejectsEmptyDNSAnswer(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "vpn.example.test:51820",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	if _, err := BuildWithResolver(context.Background(), cfg, &fakeResolver{}); err == nil {
		t.Fatal("expected empty DNS answer error")
	}
}

func TestBuildWithResolverPropagatesDNSFailure(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "vpn.example.test:51820",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	if _, err := BuildWithResolver(context.Background(), cfg, &fakeResolver{err: errors.New("DNS unavailable")}); err == nil {
		t.Fatal("expected resolver error")
	}
}

func TestBuildWithResolverSkipsInvalidAddresses(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "vpn.example.test:51820",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	resolver := &fakeResolver{ips: []netip.Addr{
		{},
		netip.MustParseAddr("203.0.113.9"),
	}}
	plan, err := BuildWithResolver(context.Background(), cfg, resolver)
	if err != nil { t.Fatal(err) }
	if len(plan.EndpointRoutes) != 1 || plan.EndpointRoutes[0] != netip.MustParsePrefix("203.0.113.9/32") {
		t.Fatalf("unexpected endpoint routes: %v", plan.EndpointRoutes)
	}
}

func TestBuildWithResolverRejectsOnlyInvalidAddresses(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "vpn.example.test:51820",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	if _, err := BuildWithResolver(context.Background(), cfg, &fakeResolver{ips: []netip.Addr{{}}}); err == nil {
		t.Fatal("expected invalid DNS answer error")
	}
}
