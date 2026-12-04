//go:build windows

// Package winvpn coordinates the AWG backend and Windows network configuration.
package winvpn

import (
	"context"
	"fmt"
	"net"
	"sync"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/awg"
	"github.com/samosvalishe/free-turn-proxy/internal/netctl"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winroute"
)

type backend interface {
	Up(*tunnel.Config, int) error
	Down() error
}


// Manager owns one Windows tunnel session. It is intentionally single-session:
// starting twice is an error rather than silently replacing active routes.
type Manager struct {
	mu sync.Mutex
	backend backend
	adapterFactory func() (winroute.NetworkAdapter, error)
	resolver winroute.Resolver
	applied *winroute.Applied
	plan winroute.Plan
	adapter winroute.NetworkAdapter
	up bool
	physicalV4 uint32
	physicalV6 uint32
	physicalSignature string
}

// New creates a manager using the native AWG backend and FreeTurn Wintun alias.
func New() *Manager { return NewWithBackend(awg.New(awg.Deps{})) }

// NewWithBackend creates a manager around an existing tunnel backend. This lets
// the mobile/TURN session and the Windows route manager own the same Wintun device.
func NewWithBackend(backend tunnel.Backend) *Manager {
	if backend == nil { backend = awg.New(awg.Deps{}) }
	return &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter, error) {
			return winroute.NewWindowsAdapter("FreeTurn")
		},
		resolver: net.DefaultResolver,
	}
}

// Start starts AWG first (creating Wintun), then applies addresses, routes and DNS.
// Endpoint names are resolved before the full-tunnel routes can redirect DNS.
func (m *Manager) Start(ctx context.Context, cfg *tunnel.Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.up {
		return fmt.Errorf("winvpn: tunnel is already running")
	}
	if cfg == nil {
		return fmt.Errorf("winvpn: nil config")
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("winvpn: invalid config: %w", err)
	}
	plan, err := winroute.BuildWithResolver(ctx, cfg, m.resolver)
	if err != nil {
		return fmt.Errorf("winvpn: build network plan: %w", err)
	}
	if err := m.backend.Up(cfg, -1); err != nil {
		return fmt.Errorf("winvpn: start AWG: %w", err)
	}
	adapter, err := m.adapterFactory()
	if err != nil {
		downErr := m.backend.Down()
		if downErr != nil { m.up = true; return fmt.Errorf("winvpn: create network adapter: %w (AWG cleanup pending; call Stop to retry: %v)", err, downErr) }
		return fmt.Errorf("winvpn: create network adapter: %w", err)
	}
	if physical, ok := adapter.(interface {
		PhysicalInterfaceIndices(context.Context) (uint32, uint32, error)
	}); ok {
		v4, v6, routeErr := physical.PhysicalInterfaceIndices(ctx)
		if routeErr != nil {
			downErr := m.backend.Down()
			if downErr != nil { m.up = true; return fmt.Errorf("winvpn: discover physical interfaces: %w (AWG cleanup pending; call Stop to retry: %v)", routeErr, downErr) }
			return fmt.Errorf("winvpn: discover physical interfaces: %w", routeErr)
		}
		if v4 == 0 && v6 == 0 {
			downErr := m.backend.Down()
			if downErr != nil {
				m.up = true
				return fmt.Errorf("winvpn: no physical default-route interface was found (AWG cleanup pending; call Stop to retry: %v)", downErr)
			}
			return fmt.Errorf("winvpn: no physical default-route interface was found")
		}
		netctl.SetPhysicalInterfaceIndices(v4, v6)
		m.physicalV4, m.physicalV6 = v4, v6
		if signer, ok := adapter.(interface { PhysicalNetworkSignature(context.Context) (string, error) }); ok {
			signature, sigErr := signer.PhysicalNetworkSignature(ctx)
			if sigErr != nil {
				netctl.SetPhysicalInterfaceIndices(0, 0)
				_ = m.backend.Down()
				return fmt.Errorf("winvpn: capture physical network signature: %w", sigErr)
			}
			m.physicalSignature = signature
		}
	}
	applied, err := winroute.Apply(ctx, adapter, plan)
	if err != nil {
		if applied != nil {
			// Network rollback was incomplete. Keep AWG alive and expose Stop as
			// the retry path; tearing down Wintun could strand installed routes.
			m.applied = applied
			m.up = true
			return fmt.Errorf("winvpn: apply network plan: %w (call Stop to retry cleanup)", err)
		}
		netctl.SetPhysicalInterfaceIndices(0, 0)
		downErr := m.backend.Down()
		if downErr != nil { m.up = true; return fmt.Errorf("winvpn: apply network plan: %w (AWG cleanup pending; call Stop to retry: %v)", err, downErr) }
		return fmt.Errorf("winvpn: apply network plan: %w", err)
	}
	m.applied = applied
	m.plan = plan
	m.adapter = adapter
	m.up = true
	return nil
}

// CheckHealth verifies that the active Windows interface still has the
// addresses, routes, DNS and MTU installed by Start. It never changes host state.
func (m *Manager) CheckHealth(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.up || m.adapter == nil {
		return fmt.Errorf("winvpn: tunnel is not active")
	}
	verifier, ok := m.adapter.(interface {
		VerifyPlan(context.Context, winroute.Plan) error
	})
	if !ok {
		return fmt.Errorf("winvpn: network adapter does not support health verification")
	}
	return verifier.VerifyPlan(ctx, m.plan)
}

// RefreshPhysicalInterfaces detects an uplink change and updates socket
// protection to use the currently preferred physical interfaces. It does not
// rewrite DNS, addresses, or routes; callers can then reconnect relay sessions.
func (m *Manager) RefreshPhysicalInterfaces(ctx context.Context) (bool, error) {
    m.mu.Lock()
    defer m.mu.Unlock()
    if !m.up || m.adapter == nil { return false, fmt.Errorf("winvpn: tunnel is not active") }
    provider, ok := m.adapter.(interface { PhysicalInterfaceIndices(context.Context) (uint32, uint32, error) })
    if !ok { return false, fmt.Errorf("winvpn: adapter does not expose physical interface discovery") }
    v4, v6, err := provider.PhysicalInterfaceIndices(ctx)
    if err != nil { return false, err }
    signature := ""
    if signer, ok := m.adapter.(interface { PhysicalNetworkSignature(context.Context) (string, error) }); ok {
        signature, err = signer.PhysicalNetworkSignature(ctx)
        if err != nil { return false, fmt.Errorf("winvpn: inspect physical network signature: %w", err) }
    }
    changed := v4 != m.physicalV4 || v6 != m.physicalV6 || (signature != "" && signature != m.physicalSignature)
    if changed {
        if repinner, ok := m.adapter.(interface { RefreshOwnedEndpointRoutes(context.Context) error }); ok {
            if err := repinner.RefreshOwnedEndpointRoutes(ctx); err != nil {
                return false, fmt.Errorf("winvpn: refresh endpoint routes after uplink change: %w", err)
            }
        }
        netctl.SetPhysicalInterfaceIndices(v4, v6)
        m.physicalV4, m.physicalV6 = v4, v6
        m.physicalSignature = signature
    }
    return changed, nil
}

// RepairRoutes restores only route entries still tracked as owned by the
// active Windows adapter. DNS and interface settings are deliberately excluded.
func (m *Manager) RepairRoutes(ctx context.Context) error {
    m.mu.Lock()
    defer m.mu.Unlock()
    if !m.up || m.adapter == nil { return fmt.Errorf("winvpn: tunnel is not active") }
    repairer, ok := m.adapter.(interface { RepairOwnedRoutes(context.Context, winroute.Plan) error })
    if !ok { return fmt.Errorf("winvpn: adapter does not support owned-route repair") }
    if err := repairer.RepairOwnedRoutes(ctx, m.plan); err != nil { return err }
    verifier, ok := m.adapter.(interface { VerifyPlan(context.Context, winroute.Plan) error })
    if !ok { return fmt.Errorf("winvpn: adapter does not support health verification") }
    return verifier.VerifyPlan(ctx, m.plan)
}

// Stop restores host DNS/routes/addresses before shutting down the AWG device.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.up {
		return nil
	}
	var networkErr error
	if m.applied != nil {
		networkErr = m.applied.Close(ctx)
		if networkErr != nil {
			// Do not close Wintun while routes may still point at it.
			return fmt.Errorf("winvpn: network cleanup incomplete; AWG remains up: %w", networkErr)
		}
		m.applied = nil
		m.adapter = nil
		m.plan = winroute.Plan{}
	}
	netctl.SetPhysicalInterfaceIndices(0, 0)
	m.physicalV4, m.physicalV6 = 0, 0
	m.physicalSignature = ""
	backendErr := m.backend.Down()
	if networkErr == nil && backendErr == nil {
		m.up = false
	}
	if networkErr != nil || backendErr != nil {
		return fmt.Errorf("winvpn: stop incomplete (network cleanup: %v; AWG shutdown: %v)", networkErr, backendErr)
	}
	m.up = false
	return nil
}
