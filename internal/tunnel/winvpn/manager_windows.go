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
	up bool
}

// New creates a manager using the native AWG backend and FreeTurn Wintun alias.
func New() *Manager {
	return &Manager{
		backend: awg.New(awg.Deps{}),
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
	applied, err := winroute.Apply(ctx, adapter, plan)
	if err != nil {
		if applied != nil {
			// Network rollback was incomplete. Keep AWG alive and expose Stop as
			// the retry path; tearing down Wintun could strand installed routes.
			m.applied = applied
			m.up = true
			return fmt.Errorf("winvpn: apply network plan: %w (call Stop to retry cleanup)", err)
		}
		downErr := m.backend.Down()
		if downErr != nil { m.up = true; return fmt.Errorf("winvpn: apply network plan: %w (AWG cleanup pending; call Stop to retry: %v)", err, downErr) }
		return fmt.Errorf("winvpn: apply network plan: %w", err)
	}
	m.applied = applied
	m.up = true
	return nil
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
	}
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
