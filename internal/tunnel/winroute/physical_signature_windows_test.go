//go:build windows

package winroute

import (
    "context"
    "strings"
    "testing"
)

func TestPhysicalNetworkSignatureIncludesGatewayAndInterface(t *testing.T) {
    adapter, err := NewWindowsAdapter("FreeTurn")
    if err != nil { t.Fatal(err) }
    calls := 0
    adapter.run = func(_ context.Context, script string) ([]byte, error) {
        calls++
        if strings.Contains(script, "0.0.0.0/0") {
            return []byte(`{"InterfaceIndex":12,"NextHop":"192.0.2.1","RouteMetric":25,"InterfaceAlias":"Ethernet"}`), nil
        }
        return []byte(`{"InterfaceIndex":18,"NextHop":"fe80::1","RouteMetric":35,"InterfaceAlias":"Wi-Fi"}`), nil
    }
    signature, err := adapter.PhysicalNetworkSignature(context.Background())
    if err != nil { t.Fatal(err) }
    for _, part := range []string{"12|192.0.2.1|25|Ethernet", "18|fe80::1|35|Wi-Fi"} {
        if !strings.Contains(signature, part) { t.Fatalf("signature %q does not contain %q", signature, part) }
    }
    if calls != 2 { t.Fatalf("expected IPv4 and IPv6 route queries, got %d", calls) }
}
