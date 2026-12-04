package winroute

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
)

// Resolver resolves peer hostnames before tunnel routes are installed.
// It should use the physical network, not the tunnel being configured.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// BuildWithResolver resolves hostname endpoints and pins every returned address
// to the physical network before full-tunnel routes are applied.
func BuildWithResolver(ctx context.Context, cfg *tunnel.Config, resolver Resolver) (Plan, error) {
	if cfg == nil {
		return Plan{}, fmt.Errorf("winroute: nil tunnel config")
	}
	if resolver == nil {
		return Plan{}, fmt.Errorf("winroute: nil endpoint resolver")
	}

	resolved := *cfg
	resolved.Peers = append([]tunnel.Peer(nil), cfg.Peers...)
	extra := make([]netip.Prefix, 0)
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
		validIPs := make([]netip.Addr, 0, len(ips))
		for _, ip := range ips {
			if !ip.IsValid() {
				continue
			}
			validIPs = append(validIPs, ip)
			bits := 128
			if ip.Is4() {
				bits = 32
			}
			extra = append(extra, netip.PrefixFrom(ip, bits))
		}
		if len(validIPs) == 0 {
			return Plan{}, fmt.Errorf("winroute: endpoint %q resolved to no valid IP addresses", host)
		}
		resolved.Peers[i].Endpoint = net.JoinHostPort(validIPs[0].String(), port)
	}
	plan, err := Build(&resolved)
	if err != nil {
		return Plan{}, err
	}
	seen := make(map[netip.Prefix]struct{}, len(plan.EndpointRoutes)+len(extra))
	for _, p := range plan.EndpointRoutes {
		seen[p] = struct{}{}
	}
	for _, p := range extra {
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		plan.EndpointRoutes = append(plan.EndpointRoutes, p)
	}
	sort.Slice(plan.EndpointRoutes, func(i, j int) bool {
		return plan.EndpointRoutes[i].String() < plan.EndpointRoutes[j].String()
	})
	return plan, nil
}
