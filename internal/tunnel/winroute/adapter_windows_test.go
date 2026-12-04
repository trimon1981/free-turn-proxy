//go:build windows

package winroute

import (
	"context"
	"net/netip"
	"strings"
	"testing"
)

func TestPowerShellQuoteEscapesSingleQuotes(t *testing.T) {
	got := psQuote("Free'Turn")
	if got != "'Free''Turn'" {
		t.Fatalf("psQuote() = %q", got)
	}
}

func TestWindowsAdapterUsesExpectedAliasAndDNSFamilies(t *testing.T) {
	var scripts []string
	adapter, err := NewWindowsAdapter("Free'Turn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		scripts = append(scripts, script)
		if len(scripts) == 1 { return []byte("[\"8.8.8.8\"]"), nil }
		return []byte{}, nil
	}
	if err := adapter.SetDNS(context.Background(), nil); err != nil { t.Fatal(err) }
	if len(scripts) != 2 { t.Fatalf("got %d scripts, want snapshot + update", len(scripts)) }
	script := scripts[1]
	if !strings.Contains(script, "'Free''Turn'") ||
		!strings.Contains(script, "-ResetServerAddresses") ||
		strings.Contains(script, "-AddressFamily") {
		t.Fatalf("unexpected DNS reset command: %s", script)
	}
}

func TestWindowsAdapterRollsBackDNSWhenUpdateFails(t *testing.T) {
	calls := 0
	var scripts []string
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		calls++
		scripts = append(scripts, script)
		switch calls {
		case 1:
			return []byte("[\"9.9.9.9\",\"2620:fe::fe\"]"), nil
		case 2:
			return nil, context.DeadlineExceeded
		default:
			return []byte{}, nil
		}
	}
	if err := adapter.SetDNS(context.Background(), []netip.Addr{netip.MustParseAddr("1.1.1.1")}); err == nil {
		t.Fatal("expected injected DNS update error")
	}
	if calls != 3 { t.Fatalf("got %d PowerShell calls, want snapshot, failed update, rollback", calls) }
	rollback := scripts[2]
	if !strings.Contains(rollback, "'9.9.9.9'") || !strings.Contains(rollback, "'2620:fe::fe'") ||
		strings.Contains(rollback, "-AddressFamily") {
		t.Fatalf("rollback did not restore both DNS families: %s", rollback)
	}
}

func TestWindowsAdapterRejectsEmptyAlias(t *testing.T) {
	if _, err := NewWindowsAdapter("  "); err == nil {
		t.Fatal("expected empty alias error")
	}
}

func TestWindowsAdapterPinsEndpointToPhysicalRoute(t *testing.T) {
	var scripts []string
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		scripts = append(scripts, script)
		if strings.Contains(script, "Find-NetRoute") {
			return []byte("{\"InterfaceIndex\":12,\"NextHop\":\"192.0.2.1\"}"), nil
		}
		return []byte{}, nil
	}
	prefix := netip.MustParsePrefix("203.0.113.8/32")
	if err := adapter.AddEndpointRoute(context.Background(), prefix); err != nil { t.Fatal(err) }
	if err := adapter.RemoveEndpointRoute(context.Background(), prefix); err != nil { t.Fatal(err) }
	if len(scripts) != 3 { t.Fatalf("got %d commands, want lookup/add/remove", len(scripts)) }
	if !strings.Contains(scripts[1], "-InterfaceIndex 12") || !strings.Contains(scripts[1], "'192.0.2.1'") || !strings.Contains(scripts[1], "Get-NetRoute -DestinationPrefix '203.0.113.8/32'") || !strings.Contains(scripts[1], "Refusing to replace an existing active endpoint route") {
		t.Fatalf("endpoint route was not pinned to physical next hop: %s", scripts[1])
	}
	if !strings.Contains(scripts[2], "-InterfaceIndex 12") {
		t.Fatalf("remove command did not target the installed physical route: %s", scripts[2])
	}
}

func TestWindowsAdapterAddsAndRemovesTunnelRoute(t *testing.T) {
	var scripts []string
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		scripts = append(scripts, script)
		if strings.Contains(script, "Get-NetIPInterface") {
			return []byte("42"), nil
		}
		return []byte{}, nil
	}
	prefix := netip.MustParsePrefix("0.0.0.0/1")
	if err := adapter.AddTunnelRoute(context.Background(), prefix); err != nil { t.Fatal(err) }
	if err := adapter.RemoveTunnelRoute(context.Background(), prefix); err != nil { t.Fatal(err) }
	if len(scripts) != 3 { t.Fatalf("got %d commands, want index/add/remove", len(scripts)) }
	if !strings.Contains(scripts[1], "-InterfaceIndex 42") || !strings.Contains(scripts[1], "-NextHop '0.0.0.0'") || !strings.Contains(scripts[1], "Get-NetRoute -DestinationPrefix '0.0.0.0/1'") || !strings.Contains(scripts[1], "Refusing to replace an existing active tunnel route") {
		t.Fatalf("unexpected tunnel route command: %s", scripts[1])
	}
	if !strings.Contains(scripts[2], "-InterfaceIndex 42") {
		t.Fatalf("unexpected tunnel route removal: %s", scripts[2])
	}
}

func TestWindowsAdapterSetsMixedFamilyDNSInOneSupportedCommand(t *testing.T) {
	var scripts []string
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		scripts = append(scripts, script)
		if len(scripts) == 1 { return []byte("[]"), nil }
		return []byte{}, nil
	}
	servers := []netip.Addr{
		netip.MustParseAddr("1.1.1.1"),
		netip.MustParseAddr("2606:4700:4700::1111"),
	}
	if err := adapter.SetDNS(context.Background(), servers); err != nil { t.Fatal(err) }
	if len(scripts) != 2 { t.Fatalf("got %d commands, want snapshot + update", len(scripts)) }
	cmd := scripts[1]
	if !strings.Contains(cmd, "'1.1.1.1'") || !strings.Contains(cmd, "'2606:4700:4700::1111'") {
		t.Fatalf("mixed DNS servers missing from command: %s", cmd)
	}
	if strings.Contains(cmd, "-AddressFamily") { t.Fatalf("unsupported AddressFamily parameter present: %s", cmd) }
}


func TestWindowsAdapterGuardsAddressConflictsAndScopesRemoval(t *testing.T) {
	var scripts []string
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		scripts = append(scripts, script)
		return []byte{}, nil
	}
	prefix := netip.MustParsePrefix("10.10.0.2/32")
	if err := adapter.AddAddress(context.Background(), prefix); err != nil { t.Fatal(err) }
	if err := adapter.RemoveAddress(context.Background(), prefix); err != nil { t.Fatal(err) }
	if len(scripts) != 2 { t.Fatalf("got %d commands, want add + remove", len(scripts)) }
	if !strings.Contains(scripts[0], "Get-NetIPAddress -IPAddress '10.10.0.2'") ||
		!strings.Contains(scripts[0], "Refusing to add an IP address that is already assigned on this host") ||
		!strings.Contains(scripts[0], "-PolicyStore ActiveStore") {
		t.Fatalf("address creation lacks conflict guard: %s", scripts[0])
	}
	if !strings.Contains(scripts[1], "-PolicyStore ActiveStore") ||
		!strings.Contains(scripts[1], "Remove-NetIPAddress -Confirm:$false -PolicyStore ActiveStore") {
		t.Fatalf("address cleanup is not limited to ActiveStore: %s", scripts[1])
	}
}


func TestPhysicalInterfaceIndicesExcludeTunnel(t *testing.T) {
	calls := 0
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(_ context.Context, script string) ([]byte, error) {
		calls++
		if !strings.Contains(script, "InterfaceAlias -ne 'FreeTurn'") {
			t.Fatalf("query does not exclude tunnel adapter: %s", script)
		}
		if strings.Contains(script, "0.0.0.0/0") { return []byte("7"), nil }
		if strings.Contains(script, "::/0") { return []byte("null"), nil }
		t.Fatalf("unexpected route query: %s", script)
		return nil, nil
	}
	v4, v6, err := adapter.PhysicalInterfaceIndices(context.Background())
	if err != nil { t.Fatalf("PhysicalInterfaceIndices: %v", err) }
	if v4 != 7 || v6 != 0 { t.Fatalf("indices = (%d, %d), want (7, 0)", v4, v6) }
	if calls != 2 { t.Fatalf("queries = %d, want 2", calls) }
}

func TestPhysicalInterfaceIndicesRequireDefaultRoute(t *testing.T) {
	adapter, err := NewWindowsAdapter("FreeTurn")
	if err != nil { t.Fatal(err) }
	adapter.run = func(context.Context, string) ([]byte, error) { return []byte("null"), nil }
	if _, _, err := adapter.PhysicalInterfaceIndices(context.Background()); err == nil {
		t.Fatal("expected an error when no physical default route exists")
	}
}
