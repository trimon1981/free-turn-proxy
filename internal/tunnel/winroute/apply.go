package winroute

import (
	"context"
	"fmt"
	"net/netip"
)

// NetworkAdapter is the privileged OS boundary. Implementations must make each
// method atomic and must not silently replace routes owned by another app.
type NetworkAdapter interface {
	CurrentDNS(context.Context) ([]netip.Addr, error)
	CurrentMTU(context.Context) (int, error)
	SetMTU(context.Context, int) error
	AddAddress(context.Context, netip.Prefix) error
	RemoveAddress(context.Context, netip.Prefix) error
	AddEndpointRoute(context.Context, netip.Prefix) error
	RemoveEndpointRoute(context.Context, netip.Prefix) error
	AddTunnelRoute(context.Context, netip.Prefix) error
	RemoveTunnelRoute(context.Context, netip.Prefix) error
	SetDNS(context.Context, []netip.Addr) error
}

// Applied tracks only changes successfully made by Apply. Close rolls them
// back in reverse order and restores the DNS configuration captured beforehand.
type Applied struct {
	adapter NetworkAdapter
	dns     []netip.Addr
	mtuSet  bool
	addresses []netip.Prefix
	endpoints []netip.Prefix
	routes []netip.Prefix
	dnsSet bool
}

// Apply applies a validated plan transactionally. DNS is changed last so that
// endpoint resolution and route setup can use the pre-existing network.
func Apply(ctx context.Context, adapter NetworkAdapter, plan Plan) (*Applied, error) {
	if adapter == nil {
		return nil, fmt.Errorf("winroute: nil network adapter")
	}
	if plan.MTU < 576 || plan.MTU > 65535 {
		return nil, fmt.Errorf("winroute: invalid interface MTU %d", plan.MTU)
	}
	previousDNS, err := adapter.CurrentDNS(ctx)
	if err != nil {
		return nil, fmt.Errorf("winroute: snapshot DNS: %w", err)
	}
	previousMTU, err := adapter.CurrentMTU(ctx)
	if err != nil {
		return nil, fmt.Errorf("winroute: snapshot MTU: %w", err)
	}
	state := &Applied{adapter: adapter, dns: append([]netip.Addr(nil), previousDNS...), mtu: previousMTU}

	fail := func(cause error) (*Applied, error) {
		if rollbackErr := state.Close(ctx); rollbackErr != nil {
			return nil, fmt.Errorf("%w (rollback also failed: %v)", cause, rollbackErr)
		}
		return nil, cause
	}

	if err := adapter.SetMTU(ctx, plan.MTU); err != nil {
		return fail(fmt.Errorf("winroute: set MTU: %w", err))
	}
	state.mtuSet = true
	for _, p := range plan.Addresses {
		if !p.IsValid() {
			return fail(fmt.Errorf("winroute: invalid interface address %q", p))
		}
		if err := adapter.AddAddress(ctx, p); err != nil {
			return fail(fmt.Errorf("winroute: add interface address %s: %w", p, err))
		}
		state.addresses = append(state.addresses, p)
	}
	for _, p := range plan.EndpointRoutes {
		if !p.IsValid() {
			return fail(fmt.Errorf("winroute: invalid endpoint route %q", p))
		}
		if err := adapter.AddEndpointRoute(ctx, p); err != nil {
			return fail(fmt.Errorf("winroute: add endpoint route %s: %w", p, err))
		}
		state.endpoints = append(state.endpoints, p)
	}
	for _, p := range plan.TunnelRoutes {
		if !p.IsValid() {
			return fail(fmt.Errorf("winroute: invalid tunnel route %q", p))
		}
		if err := adapter.AddTunnelRoute(ctx, p); err != nil {
			return fail(fmt.Errorf("winroute: add tunnel route %s: %w", p, err))
		}
		state.routes = append(state.routes, p)
	}
	if len(plan.DNS) > 0 {
		if err := adapter.SetDNS(ctx, append([]netip.Addr(nil), plan.DNS...)); err != nil {
			return fail(fmt.Errorf("winroute: set DNS: %w", err))
		}
		state.dnsSet = true
	}
	return state, nil
}

// Close restores DNS and removes only the resources created by this transaction.
func (s *Applied) Close(ctx context.Context) error {
	if s == nil || s.adapter == nil {
		return nil
	}
	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.dnsSet {
		record(s.adapter.SetDNS(ctx, append([]netip.Addr(nil), s.dns...)))
		s.dnsSet = false
	}
	for i := len(s.routes)-1; i >= 0; i-- {
		record(s.adapter.RemoveTunnelRoute(ctx, s.routes[i]))
	}
	s.routes = nil
	for i := len(s.endpoints)-1; i >= 0; i-- {
		record(s.adapter.RemoveEndpointRoute(ctx, s.endpoints[i]))
	}
	s.endpoints = nil
	for i := len(s.addresses)-1; i >= 0; i-- {
		record(s.adapter.RemoveAddress(ctx, s.addresses[i]))
	}
	s.addresses = nil
	if s.mtuSet {
		record(s.adapter.SetMTU(ctx, s.mtu))
		s.mtuSet = false
	}
	s.adapter = nil
	return firstErr
}
