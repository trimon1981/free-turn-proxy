package winroute

import (
	"net/netip"
	"reflect"
	"testing"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
)

func TestBuildSplitsDefaultRoutesAndPinsPeerEndpoint(t *testing.T) {
	cfg := &tunnel.Config{
			MTU: 1380,
			Addresses: []netip.Prefix{netip.MustParsePrefix("10.64.0.2/24"), netip.MustParsePrefix("fd00::2/64")},
		DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1")},
		Peers: []tunnel.Peer{{
			Endpoint: "203.0.113.7:51820",
			AllowedIPs: []netip.Prefix{
				netip.MustParsePrefix("0.0.0.0/0"),
				netip.MustParsePrefix("::/0"),
				netip.MustParsePrefix("10.0.0.0/8"),
			},
		}},
	}

	got, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	wantTunnel := []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/1"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("128.0.0.0/1"),
		netip.MustParsePrefix("8000::/1"),
		netip.MustParsePrefix("::/1"),
	}
	if !reflect.DeepEqual(got.TunnelRoutes, wantTunnel) {
		t.Fatalf("TunnelRoutes = %v, want %v", got.TunnelRoutes, wantTunnel)
	}
	wantEndpoint := []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	if !reflect.DeepEqual(got.EndpointRoutes, wantEndpoint) {
		t.Fatalf("EndpointRoutes = %v, want %v", got.EndpointRoutes, wantEndpoint)
	}
	if got.MTU != cfg.MTU {
		t.Fatalf("MTU = %d, want %d", got.MTU, cfg.MTU)
	}
	if !reflect.DeepEqual(got.Addresses, cfg.Addresses) {
		t.Fatalf("Addresses = %v, want %v", got.Addresses, cfg.Addresses)
	}
	if !reflect.DeepEqual(got.DNS, cfg.DNS) {
		t.Fatalf("DNS = %v, want %v", got.DNS, cfg.DNS)
	}
}

func TestBuildDeduplicatesPrefixes(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{
		{AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}},
		{AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}},
	}}
	got, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TunnelRoutes) != 1 {
		t.Fatalf("got %d routes, want 1", len(got.TunnelRoutes))
	}
}

func TestBuildRejectsHostnameEndpointUntilResolved(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "vpn.example.test:51820",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	if _, err := Build(cfg); err == nil {
		t.Fatal("expected hostname endpoint error")
	}
}

func TestBuildRejectsMalformedEndpoint(t *testing.T) {
	cfg := &tunnel.Config{Peers: []tunnel.Peer{{
		Endpoint: "not-an-endpoint",
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}}}
	if _, err := Build(cfg); err == nil {
		t.Fatal("expected malformed endpoint error")
	}
}

func TestBuildRejectsInvalidInterfaceAddress(t *testing.T) {
	cfg := &tunnel.Config{
		Addresses: []netip.Prefix{{}},
		Peers: []tunnel.Peer{{
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		}},
	}
	if _, err := Build(cfg); err == nil {
		t.Fatal("expected invalid interface address error")
	}
}
