// Package winroute builds a safe, deterministic route plan for a Windows
// Wintun host. It does not modify the host network; applying the plan is a
// separate privileged operation with rollback.
package winroute

import (
	"fmt"
	"net"
	"net/netip"
	"sort"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
)

// Plan contains routes that must be sent through Wintun and endpoint routes
// that must remain on the physical network to avoid routing the tunnel into itself.
type Plan struct {
	Addresses      []netip.Prefix
	MTU            int
	TunnelRoutes   []netip.Prefix
	EndpointRoutes []netip.Prefix
	DNS            []netip.Addr
}

// Build validates and builds the route plan from a parsed WireGuard config.
// Default routes are represented as two /1 routes so a more-specific physical
// endpoint route can continue to use the original network interface.
func Build(cfg *tunnel.Config) (Plan, error) {
	if cfg == nil {
		return Plan{}, fmt.Errorf("winroute: nil tunnel config")
	}
	var out Plan
	out.MTU = cfg.MTU
	for _, address := range cfg.Addresses {
		if !address.IsValid() {
			return Plan{}, fmt.Errorf("winroute: invalid interface address prefix %q", address)
		}
		out.Addresses = append(out.Addresses, address.Masked())
	}
	sort.Slice(out.Addresses, func(i, j int) bool { return out.Addresses[i].String() < out.Addresses[j].String() })
	seenTunnel := map[netip.Prefix]struct{}{}
	seenEndpoint := map[netip.Prefix]struct{}{}

	for i, peer := range cfg.Peers {
		for _, raw := range peer.AllowedIPs {
			p := raw.Masked()
			if !p.IsValid() {
				return Plan{}, fmt.Errorf("winroute: peer[%d] has invalid AllowedIPs prefix", i)
			}
			if p == netip.MustParsePrefix("0.0.0.0/0") {
				addPrefix(&out.TunnelRoutes, seenTunnel, netip.MustParsePrefix("0.0.0.0/1"))
				addPrefix(&out.TunnelRoutes, seenTunnel, netip.MustParsePrefix("128.0.0.0/1"))
				continue
			}
			if p == netip.MustParsePrefix("::/0") {
				addPrefix(&out.TunnelRoutes, seenTunnel, netip.MustParsePrefix("::/1"))
				addPrefix(&out.TunnelRoutes, seenTunnel, netip.MustParsePrefix("8000::/1"))
				continue
			}
			addPrefix(&out.TunnelRoutes, seenTunnel, p)
		}

		if peer.Endpoint == "" {
			continue
		}
		host, _, err := net.SplitHostPort(peer.Endpoint)
		if err != nil {
			return Plan{}, fmt.Errorf("winroute: peer[%d] endpoint %q must be ip:port", i, peer.Endpoint)
		}
		addr, err := netip.ParseAddr(host)
		if err != nil {
			return Plan{}, fmt.Errorf("winroute: peer[%d] endpoint host %q must be resolved to an IP before route setup", i, host)
		}
		bits := 128
		if addr.Is4() {
			bits = 32
		}
		addPrefix(&out.EndpointRoutes, seenEndpoint, netip.PrefixFrom(addr, bits))
	}

	out.DNS = append(out.DNS, cfg.DNS...)
	sort.Slice(out.TunnelRoutes, func(i, j int) bool {
		return out.TunnelRoutes[i].String() < out.TunnelRoutes[j].String()
	})
	sort.Slice(out.EndpointRoutes, func(i, j int) bool {
		return out.EndpointRoutes[i].String() < out.EndpointRoutes[j].String()
	})
	return out, nil
}

func addPrefix(dst *[]netip.Prefix, seen map[netip.Prefix]struct{}, p netip.Prefix) {
	if _, ok := seen[p]; ok {
		return
	}
	seen[p] = struct{}{}
	*dst = append(*dst, p)
}
