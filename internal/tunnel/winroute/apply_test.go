package winroute

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"net/netip"
)

type fakeAdapter struct {
	events []string
	failAt string
	currentDNS []netip.Addr
}

func (f *fakeAdapter) call(event string) error {
	f.events = append(f.events, event)
	if f.failAt == event {
		return errors.New("injected failure")
	}
	return nil
}
func (f *fakeAdapter) CurrentDNS(context.Context) ([]netip.Addr, error) {
	if err := f.call("snapshot-dns"); err != nil { return nil, err }
	if f.currentDNS != nil { return append([]netip.Addr(nil), f.currentDNS...), nil }
	return []netip.Addr{netip.MustParseAddr("9.9.9.9")}, nil
}
func (f *fakeAdapter) CurrentMTU(context.Context) (int, error) {
	if err := f.call("snapshot-mtu"); err != nil { return 0, err }
	return 1500, nil
}
func (f *fakeAdapter) SetMTU(_ context.Context, mtu int) error { return f.call("mtu:"+itoa(mtu)) }
func (f *fakeAdapter) AddAddress(_ context.Context, p netip.Prefix) error { return f.call("address+:"+p.String()) }
func (f *fakeAdapter) RemoveAddress(_ context.Context, p netip.Prefix) error { return f.call("address-:"+p.String()) }
func (f *fakeAdapter) AddEndpointRoute(_ context.Context, p netip.Prefix) error { return f.call("endpoint+:"+p.String()) }
func (f *fakeAdapter) RemoveEndpointRoute(_ context.Context, p netip.Prefix) error { return f.call("endpoint-:"+p.String()) }
func (f *fakeAdapter) AddTunnelRoute(_ context.Context, p netip.Prefix) error { return f.call("route+:"+p.String()) }
func (f *fakeAdapter) RemoveTunnelRoute(_ context.Context, p netip.Prefix) error { return f.call("route-:"+p.String()) }
func (f *fakeAdapter) SetDNS(_ context.Context, ips []netip.Addr) error {
	values := make([]string, len(ips))
	for i := range ips { values[i] = ips[i].String() }
	if err := f.call("dns:"+join(values)); err != nil { return err }; f.currentDNS = append([]netip.Addr(nil), ips...); return nil
}
func itoa(v int) string {
	if v == 0 { return "0" }
	var b [20]byte
	i := len(b)
	for v > 0 { i--; b[i] = byte('0'+v%10); v/=10 }
	return string(b[i:])
}
func join(values []string) string {
	out := ""
	for i, v := range values { if i > 0 { out += "," }; out += v }
	return out
}

func TestApplyAndCloseAreTransactional(t *testing.T) {
	a := &fakeAdapter{}
	plan := Plan{
		MTU: 1380,
		Addresses: []netip.Prefix{netip.MustParsePrefix("10.64.0.2/24")},
		EndpointRoutes: []netip.Prefix{netip.MustParsePrefix("203.0.113.8/32")},
		TunnelRoutes: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1")},
		DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1")},
	}
	state, err := Apply(context.Background(), a, plan)
	if err != nil { t.Fatal(err) }
	if err := state.Close(context.Background()); err != nil { t.Fatal(err) }
	want := []string{
		"snapshot-dns", "snapshot-mtu", "mtu:1380",
		"address+:10.64.0.2/24", "endpoint+:203.0.113.8/32",
		"route+:0.0.0.0/1", "dns:1.1.1.1",
		"snapshot-dns", "dns:9.9.9.9", "route-:0.0.0.0/1",
		"endpoint-:203.0.113.8/32", "address-:10.64.0.2/24", "mtu:1500",
	}
	if !reflect.DeepEqual(a.events, want) { t.Fatalf("events=%v, want %v", a.events, want) }
}

func TestApplyRollsBackWhenRouteAdditionFails(t *testing.T) {
	a := &fakeAdapter{failAt: "route+:10.0.0.0/8"}
	plan := Plan{
		MTU: 1280,
		Addresses: []netip.Prefix{netip.MustParsePrefix("10.64.0.2/24")},
		EndpointRoutes: []netip.Prefix{netip.MustParsePrefix("203.0.113.8/32")},
		TunnelRoutes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
	if _, err := Apply(context.Background(), a, plan); err == nil { t.Fatal("expected injected failure") }
	wantTail := []string{"endpoint-:203.0.113.8/32", "address-:10.64.0.2/24", "mtu:1500"}
	got := a.events[len(a.events)-len(wantTail):]
	if !reflect.DeepEqual(got, wantTail) { t.Fatalf("rollback tail=%v, want %v", got, wantTail) }
}

func TestCloseCanRetryFailedCleanup(t *testing.T) {
	a := &fakeAdapter{failAt: "route-:10.0.0.0/8"}
	state := &Applied{
		adapter: a,
		routes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
	if err := state.Close(context.Background()); err == nil {
		t.Fatal("expected first cleanup attempt to fail")
	}
	if state.adapter == nil || len(state.routes) != 1 {
		t.Fatal("failed cleanup state was discarded")
	}
	a.failAt = ""
	if err := state.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state.adapter != nil || len(state.routes) != 0 {
		t.Fatal("cleanup state should be cleared after successful retry")
	}
}

func TestApplyRejectsInvalidMTUBeforeChangingNetwork(t *testing.T) {
	a := &fakeAdapter{}
	if _, err := Apply(context.Background(), a, Plan{MTU: 0}); err == nil { t.Fatal("expected invalid MTU") }
	if len(a.events) != 0 { t.Fatalf("network touched before validation: %v", a.events) }
}

func TestApplyRestoresDNSWhenDNSUpdateReportsFailure(t *testing.T) {
	a := &fakeAdapter{failAt: "dns:1.1.1.1"}
	plan := Plan{
		MTU: 1280,
		DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1")},
	}
	state, err := Apply(context.Background(), a, plan)
	if err == nil { t.Fatal("expected DNS update failure") }
	if state != nil { t.Fatal("expected completed rollback to discard state") }
	wantTail := []string{"dns:1.1.1.1", "dns:9.9.9.9", "mtu:1500"}
	got := a.events[len(a.events)-len(wantTail):]
	if !reflect.DeepEqual(got, wantTail) { t.Fatalf("rollback tail=%v, want %v", got, wantTail) }
}

func TestApplyValidatesEntirePlanBeforeTouchingHost(t *testing.T) {
	tests := []struct { name string; plan Plan }{
		{name:"invalid later address", plan:Plan{MTU:1280, Addresses:[]netip.Prefix{netip.MustParsePrefix("10.0.0.2/24"), {}}}},
		{name:"duplicate tunnel route", plan:Plan{MTU:1280, TunnelRoutes:[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8")}}},
		{name:"invalid DNS", plan:Plan{MTU:1280, DNS:[]netip.Addr{{}}}},
		{name:"duplicate DNS", plan:Plan{MTU:1280, DNS:[]netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.1.1.1")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &fakeAdapter{}
			if _, err := Apply(context.Background(), a, tt.plan); err == nil { t.Fatal("expected validation error") }
			if len(a.events) != 0 { t.Fatalf("host was queried or changed before validation: %v", a.events) }
		})
	}
}


func TestClosePreservesDNSChangedByUser(t *testing.T) {
	a := &fakeAdapter{}
	plan := Plan{MTU: 1380, DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1")}}
	state, err := Apply(context.Background(), a, plan)
	if err != nil { t.Fatal(err) }
	// Simulate a user or Windows network manager changing DNS while connected.
	a.currentDNS = []netip.Addr{netip.MustParseAddr("8.8.8.8")}
	if err := state.Close(context.Background()); err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(a.currentDNS, []netip.Addr{netip.MustParseAddr("8.8.8.8")}) {
		t.Fatalf("external DNS change was overwritten: %v", a.currentDNS)
	}
	for _, event := range a.events {
		if event == "dns:9.9.9.9" { t.Fatal("shutdown restored stale DNS over user's change") }
	}
}

func TestCloseRestoresDNSWhenStillOwned(t *testing.T) {
	a := &fakeAdapter{}
	plan := Plan{MTU: 1380, DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1")}}
	state, err := Apply(context.Background(), a, plan)
	if err != nil { t.Fatal(err) }
	if err := state.Close(context.Background()); err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(a.currentDNS, []netip.Addr{netip.MustParseAddr("9.9.9.9")}) {
		t.Fatalf("expected original DNS to be restored, got %v", a.currentDNS)
	}
}
