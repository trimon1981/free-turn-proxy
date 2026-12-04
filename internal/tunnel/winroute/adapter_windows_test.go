//go:build windows

package winroute

import (
	"context"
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
		return []byte{}, nil
	}
	if err := adapter.SetDNS(context.Background(), nil); err != nil { t.Fatal(err) }
	if len(scripts) != 1 { t.Fatalf("got %d scripts, want 1", len(scripts)) }
	script := scripts[0]
	if !strings.Contains(script, "'Free''Turn'") ||
		!strings.Contains(script, "-AddressFamily IPv4 -ResetServerAddresses") ||
		!strings.Contains(script, "-AddressFamily IPv6 -ResetServerAddresses") {
		t.Fatalf("unexpected DNS reset command: %s", script)
	}
}

func TestWindowsAdapterRejectsEmptyAlias(t *testing.T) {
	if _, err := NewWindowsAdapter("  "); err == nil {
		t.Fatal("expected empty alias error")
	}
}
