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
		!strings.Contains(script, "-AddressFamily IPv4 -ResetServerAddresses") ||
		!strings.Contains(script, "-AddressFamily IPv6 -ResetServerAddresses") {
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
	if !strings.Contains(rollback, "'9.9.9.9'") || !strings.Contains(rollback, "'2620:fe::fe'") {
		t.Fatalf("rollback did not restore both DNS families: %s", rollback)
	}
}

func TestWindowsAdapterRejectsEmptyAlias(t *testing.T) {
	if _, err := NewWindowsAdapter("  "); err == nil {
		t.Fatal("expected empty alias error")
	}
}
