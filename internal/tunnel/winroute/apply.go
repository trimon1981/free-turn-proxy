package winroute

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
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
	expectedDNS []netip.Addr
	mtu     int
	mtuSet  bool
	addresses []netip.Prefix
	endpoints []netip.Prefix
	routes []netip.Prefix
	dnsSet bool
}

func validatePlan(plan Plan) error {
	checkPrefixes := func(kind string, prefixes []netip.Prefix) error {
		seen := make(map[netip.Prefix]struct{}, len(prefixes))
		for _, prefix := range prefixes {
			if !prefix.IsValid() { return fmt.Errorf("winroute: invalid %s prefix %q", kind, prefix) }
			if _, exists := seen[prefix]; exists { return fmt.Errorf("winroute: duplicate %s prefix %s", kind, prefix) }
			seen[prefix] = struct{}{}
		}
		return nil
	}
	if err := checkPrefixes("interface address", plan.Addresses); err != nil { return err }
	if err := checkPrefixes("endpoint route", plan.EndpointRoutes); err != nil { return err }
	if err := checkPrefixes("tunnel route", plan.TunnelRoutes); err != nil { return err }
	seenDNS := make(map[netip.Addr]struct{}, len(plan.DNS))
	for _, address := range plan.DNS {
		if !address.IsValid() { return fmt.Errorf("winroute: invalid DNS address %q", address) }
		if _, exists := seenDNS[address]; exists { return fmt.Errorf("winroute: duplicate DNS address %s", address) }
		seenDNS[address] = struct{}{}
	}
	return nil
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
	// Validate the full plan before querying or mutating host network state.
	if err := validatePlan(plan); err != nil { return nil, err }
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
		if rollbackErr := state.close(ctx, true); rollbackErr != nil {
			// Return the still-live transaction so the caller can retry cleanup.
			return state, fmt.Errorf("%w (rollback also failed: %v)", cause, rollbackErr)
		}
		return nil, cause
	}

	if err := adapter.SetMTU(ctx, plan.MTU); err != nil {
		return fail(fmt.Errorf("winroute: set MTU: %w", err))
	}
	state.mtuSet = true
	for _, p := range plan.Addresses {
		if err := adapter.AddAddress(ctx, p); err != nil {
			return fail(fmt.Errorf("winroute: add interface address %s: %w", p, err))
		}
		state.addresses = append(state.addresses, p)
	}
	for _, p := range plan.EndpointRoutes {
		if err := adapter.AddEndpointRoute(ctx, p); err != nil {
			return fail(fmt.Errorf("winroute: add endpoint route %s: %w", p, err))
		}
		state.endpoints = append(state.endpoints, p)
	}
	for _, p := range plan.TunnelRoutes {
		if err := adapter.AddTunnelRoute(ctx, p); err != nil {
			return fail(fmt.Errorf("winroute: add tunnel route %s: %w", p, err))
		}
		state.routes = append(state.routes, p)
	}
	if len(plan.DNS) > 0 {
		// Mark DNS as potentially changed before the call: an adapter may have
		// applied IPv4 but failed while applying IPv6. Close must restore snapshot.
		state.dnsSet = true
		state.expectedDNS = append([]netip.Addr(nil), plan.DNS...)
		if err := adapter.SetDNS(ctx, append([]netip.Addr(nil), plan.DNS...)); err != nil {
			return fail(fmt.Errorf("winroute: set DNS: %w", err))
		}
	}
	return state, nil
}

// Close restores DNS and removes only the resources created by this transaction.
func (s *Applied) Close(ctx context.Context) error {
	return s.close(ctx, false)
}

// close forceDNS is used only for rollback inside Apply. Normal shutdown
// preserves DNS edits made externally after the tunnel was connected.
func (s *Applied) close(ctx context.Context, forceDNS bool) error {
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
		restore := forceDNS
		if !restore {
			current, err := s.adapter.CurrentDNS(ctx)
			if err != nil {
				record(fmt.Errorf("winroute: inspect DNS ownership before restore: %w", err))
			} else {
				restore = sameDNSSet(current, s.expectedDNS)
			}
		}
		if restore {
			if err := s.adapter.SetDNS(ctx, append([]netip.Addr(nil), s.dns...)); err != nil {
				record(err)
			} else {
				s.dnsSet = false
			}
		} else if firstErr == nil {
			s.dnsSet = false
		}
	}
	removePrefixes := func(items []netip.Prefix, remove func(context.Context, netip.Prefix) error) []netip.Prefix {
		remaining := make([]netip.Prefix, 0, len(items))
		for i := len(items)-1; i >= 0; i-- {
			if err := remove(ctx, items[i]); err != nil {
				record(err)
				remaining = append(remaining, items[i])
			}
		}
		return remaining
	}
	s.routes = removePrefixes(s.routes, s.adapter.RemoveTunnelRoute)
	s.endpoints = removePrefixes(s.endpoints, s.adapter.RemoveEndpointRoute)
	s.addresses = removePrefixes(s.addresses, s.adapter.RemoveAddress)
	if s.mtuSet {
		if err := s.adapter.SetMTU(ctx, s.mtu); err != nil {
			record(err)
		} else {
			s.mtuSet = false
		}
	}
	if !s.dnsSet && !s.mtuSet && len(s.routes) == 0 && len(s.endpoints) == 0 && len(s.addresses) == 0 {
		s.adapter = nil
	}
	return firstErr
}


// sameDNSSet compares resolver addresses independent of Windows enumeration order.
func sameDNSSet(a, b []netip.Addr) bool {
	if len(a) != len(b) { return false }
	aa := append([]netip.Addr(nil), a...)
	bb := append([]netip.Addr(nil), b...)
	slices.SortFunc(aa, func(x, y netip.Addr) int { return x.Compare(y) })
	slices.SortFunc(bb, func(x, y netip.Addr) int { return x.Compare(y) })
	return slices.Equal(aa, bb)
}
