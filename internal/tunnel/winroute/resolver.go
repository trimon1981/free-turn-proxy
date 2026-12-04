package winroute

import (
	"context"
	"fmt"
	"net"
	"net/netip"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
)

// Resolver resolves a peer hostname before tunnel routes are installed.
// Implementations should use the physical network, not the tunnel being configured.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// BuildWithResolver builds a route plan and resolves hostname endpoints before
// any full-tunnel routes are applied. All returned addresses are pinned to the
// physical interface so the peer remains reachable outside Wintun.
func BuildWithResolver(ctx context.Context, cfg *tunnel.Config, resolver Resolver) (Plan, error) {
	if cfg == nil {
		return Plan{}, fmt.Errorf("winroute: nil tunnel config")
	}
	if resolver == nil {
		return Plan{}, fmt.Errorf("winroute: nil endpoint resolver")
	}

	resolved := *cfg
	resolved.Peers = append([]tunnel.Peer(nil), cfg.Peers...)
	for i := range resolved.Peers {
		endpoint := resolved.Peers[i].Endpoint
		if endpoint == "" {
			continue
		}
		host, port, err := net.SplitHostPort(endpoint)
		if err != nil {
			return Plan{}, fmt.Errorf("winroute: peer[%d] endpoint %q must be host:port: %w", i, endpoint, err)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			continue
		}
		ips, err := resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return Plan{}, fmt.Errorf("winroute: resolve peer[%d] endpoint %q: %w", i, host, err)
		}
		if len(ips) == 0 {
			return Plan{}, fmt.Errorf("winroute: endpoint %q resolved to no IP addresses", host)
		}
		// Build() accepts one endpoint per peer. Keep the first resolved address
		// here; append additional addresses as separate endpoint routes below.
		resolved.Peers[i].Endpoint = net.JoinHostPort(ips[0].String(), port)
	}
	plan, err := Build(&resolved)
	if err != nil {
		return Plan{}, err
	}

	seen := make(map[netip.Prefix]struct{}, len(plan.EndpointRoutes))
	for _, p := range plan.EndpointRoutes {
		seen[p] = struct{}{}
	}
	for i, peer := range cfg.Peers {
		if peer.Endpoint == "" {
			continue
		}
		host, port, err := net.SplitHostPort(peer.Endpoint)
		if err != nil {
			return Plan{}, fmt.Errorf("winroute: peer[%d] endpoint %q must be host:port: %w", i, peer.Endpoint, err)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			continue
		}
		ips, err := resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return Plan{}, fmt.Errorf("winroute: resolve peer[%d] endpoint %q: %w", i, host, err)
		}
		for _, ip := range ips {
			if !ip.IsValid() {
				continue
			}
			bits := 128
			if ip.Is4() {
				bits = 32
			}
			prefix := netip.PrefixFrom(ip, bits)
			if _, ok := seen[prefix]; !ok {
				seen[prefix] = struct{}{}
				plan.EndpointRoutes = append(plan.EndpointRoutes, prefix)
			}
		}
	}
	sortPrefixes(plan.EndpointRoutes)
	return plan, nil
}
