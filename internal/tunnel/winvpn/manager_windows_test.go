//go:build windows

package winvpn

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/samosvalishe/free-turn-proxy/internal/tunnel"
	"github.com/samosvalishe/free-turn-proxy/internal/tunnel/winroute"
)

type fakeBackend struct { upCalls, downCalls int; upErr, downErr error }
func (f *fakeBackend) Up(_ *tunnel.Config, _ int) error { f.upCalls++; return f.upErr }
func (f *fakeBackend) Down() error { f.downCalls++; return f.downErr }

type fakeNetwork struct { fail bool; failRemove bool }
func (f *fakeNetwork) CurrentDNS(context.Context) ([]netip.Addr,error) { return []netip.Addr{netip.MustParseAddr("9.9.9.9")},nil }
func (f *fakeNetwork) CurrentMTU(context.Context) (int,error) { return 1500,nil }
func (f *fakeNetwork) SetMTU(context.Context,int) error { return nil }
func (f *fakeNetwork) AddAddress(context.Context,netip.Prefix) error { return nil }
func (f *fakeNetwork) RemoveAddress(context.Context,netip.Prefix) error { return nil }
func (f *fakeNetwork) AddEndpointRoute(context.Context,netip.Prefix) error { return nil }
func (f *fakeNetwork) RemoveEndpointRoute(context.Context,netip.Prefix) error { return nil }
func (f *fakeNetwork) AddTunnelRoute(context.Context,netip.Prefix) error { if f.fail { return errors.New("injected route failure") }; return nil }
func (f *fakeNetwork) RemoveTunnelRoute(context.Context,netip.Prefix) error { if f.failRemove { return errors.New("injected cleanup failure") }; return nil }
func (f *fakeNetwork) SetDNS(context.Context,[]netip.Addr) error { return nil }

func validConfig() *tunnel.Config {
	var private, public tunnel.Key
	private[0], public[0] = 1, 2
	return &tunnel.Config{
		PrivateKey: private,
		MTU: 1280,
		Addresses: []netip.Prefix{netip.MustParsePrefix("10.64.0.2/24")},
		Peers: []tunnel.Peer{{
			PublicKey: public,
			Endpoint: "203.0.113.10:51820",
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		}},
	}
}

func TestManagerStartsAndStopsInOrder(t *testing.T) {
	backend := &fakeBackend{}
	network := &fakeNetwork{}
	manager := &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter,error) { return network,nil },
		resolver: net.DefaultResolver,
	}
	if err := manager.Start(context.Background(), validConfig()); err != nil { t.Fatal(err) }
	if backend.upCalls != 1 || backend.downCalls != 0 { t.Fatalf("backend calls after start: up=%d down=%d", backend.upCalls, backend.downCalls) }
	if err := manager.Stop(context.Background()); err != nil { t.Fatal(err) }
	if backend.downCalls != 1 { t.Fatalf("down calls=%d, want 1", backend.downCalls) }
	if manager.up { t.Fatal("manager should be stopped") }
}

func TestManagerStopsBackendWhenNetworkSetupFails(t *testing.T) {
	backend := &fakeBackend{}
	network := &fakeNetwork{fail:true}
	manager := &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter,error) { return network,nil },
		resolver: net.DefaultResolver,
	}
	if err := manager.Start(context.Background(), validConfig()); err == nil { t.Fatal("expected network setup failure") }
	if backend.upCalls != 1 || backend.downCalls != 1 { t.Fatalf("backend calls: up=%d down=%d", backend.upCalls, backend.downCalls) }
	if manager.up { t.Fatal("manager must not be marked up after failure") }
}

func TestManagerRejectsSecondStart(t *testing.T) {
	backend := &fakeBackend{}
	network := &fakeNetwork{}
	manager := &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter,error) { return network,nil },
		resolver: net.DefaultResolver,
	}
	if err := manager.Start(context.Background(), validConfig()); err != nil { t.Fatal(err) }
	if err := manager.Start(context.Background(), validConfig()); err == nil { t.Fatal("expected duplicate start error") }
	if backend.upCalls != 1 { t.Fatalf("up calls=%d, want 1", backend.upCalls) }
}

func TestManagerKeepsBackendUpUntilNetworkCleanupSucceeds(t *testing.T) {
	backend := &fakeBackend{}
	network := &fakeNetwork{}
	manager := &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter,error) { return network,nil },
		resolver: net.DefaultResolver,
	}
	if err := manager.Start(context.Background(), validConfig()); err != nil { t.Fatal(err) }
	network.failRemove = true
	if err := manager.Stop(context.Background()); err == nil { t.Fatal("expected cleanup failure") }
	if backend.downCalls != 0 { t.Fatalf("backend stopped despite failed network cleanup: down=%d", backend.downCalls) }
	if !manager.up { t.Fatal("manager should remain active while cleanup is pending") }
	network.failRemove = false
	if err := manager.Stop(context.Background()); err != nil { t.Fatal(err) }
	if backend.downCalls != 1 { t.Fatalf("down calls=%d, want 1", backend.downCalls) }
	if manager.up { t.Fatal("manager should be stopped after successful retry") }
}


func TestManagerRetriesBackendCleanupAfterAdapterFactoryFailure(t *testing.T) {
	backend := &fakeBackend{downErr: errors.New("temporary backend shutdown failure")}
	manager := &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter,error) { return nil, errors.New("adapter creation failed") },
		resolver: net.DefaultResolver,
	}
	if err := manager.Start(context.Background(), validConfig()); err == nil { t.Fatal("expected adapter creation failure") }
	if !manager.up { t.Fatal("manager must retain pending backend cleanup state") }
	backend.downErr = nil
	if err := manager.Stop(context.Background()); err != nil { t.Fatal(err) }
	if backend.downCalls != 2 { t.Fatalf("down calls=%d, want retry", backend.downCalls) }
	if manager.up { t.Fatal("manager should be stopped after cleanup retry") }
}

func TestManagerRetriesBackendCleanupAfterApplyFailure(t *testing.T) {
	backend := &fakeBackend{downErr: errors.New("temporary backend shutdown failure")}
	network := &fakeNetwork{fail:true}
	manager := &Manager{
		backend: backend,
		adapterFactory: func() (winroute.NetworkAdapter,error) { return network,nil },
		resolver: net.DefaultResolver,
	}
	if err := manager.Start(context.Background(), validConfig()); err == nil { t.Fatal("expected network setup failure") }
	if !manager.up { t.Fatal("manager must retain pending backend cleanup state") }
	backend.downErr = nil
	if err := manager.Stop(context.Background()); err != nil { t.Fatal(err) }
	if backend.downCalls != 2 { t.Fatalf("down calls=%d, want retry", backend.downCalls) }
	if manager.up { t.Fatal("manager should be stopped after cleanup retry") }
}
