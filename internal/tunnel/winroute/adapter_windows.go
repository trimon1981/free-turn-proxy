//go:build windows

package winroute

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
	"sync"
)

// WindowsAdapter applies network settings to the named Wintun interface.
// It requires an elevated process and PowerShell with the NetTCPIP module.
type WindowsAdapter struct {
	Alias string
	run   func(context.Context, string) ([]byte, error)
	mu    sync.Mutex
	endpointRoutes map[netip.Prefix]physicalRoute
	tunnelRoutes map[netip.Prefix]int
}

type physicalRoute struct {
	InterfaceIndex int
	NextHop string
}

// NewWindowsAdapter creates an adapter for the Wintun interface alias (normally "FreeTurn").
func NewWindowsAdapter(alias string) (*WindowsAdapter, error) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return nil, fmt.Errorf("winroute: Windows interface alias is required")
	}
	return &WindowsAdapter{
		Alias: alias,
		run: runPowerShell,
		endpointRoutes: make(map[netip.Prefix]physicalRoute),
		tunnelRoutes: make(map[netip.Prefix]int),
	}, nil
}

func runPowerShell(ctx context.Context, script string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("PowerShell command failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func psQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func (w *WindowsAdapter) command(ctx context.Context, script string) ([]byte, error) {
	if w == nil || w.run == nil { return nil, fmt.Errorf("winroute: Windows adapter is not initialized") }
	return w.run(ctx, "$ErrorActionPreference = 'Stop'; "+script)
}

func (w *WindowsAdapter) interfaceIndex(ctx context.Context, addr netip.Addr) (int, error) {
	family := "IPv4"
	if addr.Is6() { family = "IPv6" }
	script := fmt.Sprintf("(Get-NetIPInterface -InterfaceAlias %s -AddressFamily %s | Select-Object -First 1 -ExpandProperty InterfaceIndex) | ConvertTo-Json -Compress", psQuote(w.Alias), family)
	out, err := w.command(ctx, script)
	if err != nil { return 0, err }
	var index int
	if err := json.Unmarshal(out, &index); err != nil || index <= 0 {
		return 0, fmt.Errorf("winroute: cannot determine %s interface index for %q", family, w.Alias)
	}
	return index, nil
}

func (w *WindowsAdapter) CurrentDNS(ctx context.Context) ([]netip.Addr, error) {
	script := fmt.Sprintf("Get-DnsClientServerAddress -InterfaceAlias %s | ForEach-Object { $_.ServerAddresses } | ConvertTo-Json -Compress", psQuote(w.Alias))
	out, err := w.command(ctx, script)
	if err != nil { return nil, err }
	var values []string
	if len(strings.TrimSpace(string(out))) == 0 || strings.TrimSpace(string(out)) == "null" { return nil, nil }
	if err := json.Unmarshal(out, &values); err != nil {
		var single string
		if e := json.Unmarshal(out, &single); e != nil { return nil, fmt.Errorf("winroute: parse DNS snapshot: %w", err) }
		values = []string{single}
	}
	result := make([]netip.Addr, 0, len(values))
	for _, value := range values {
		if ip, err := netip.ParseAddr(value); err == nil { result = append(result, ip) }
	}
	return result, nil
}

func (w *WindowsAdapter) CurrentMTU(ctx context.Context) (int, error) {
	script := fmt.Sprintf("(Get-NetIPInterface -InterfaceAlias %s -AddressFamily IPv4 | Select-Object -First 1 -ExpandProperty NlMtuBytes) | ConvertTo-Json -Compress", psQuote(w.Alias))
	out, err := w.command(ctx, script)
	if err != nil { return 0, err }
	var mtu int
	if err := json.Unmarshal(out, &mtu); err != nil || mtu <= 0 { return 0, fmt.Errorf("winroute: parse current MTU: %q", strings.TrimSpace(string(out))) }
	return mtu, nil
}

func (w *WindowsAdapter) SetMTU(ctx context.Context, mtu int) error {
	if mtu < 576 || mtu > 65535 { return fmt.Errorf("winroute: invalid MTU %d", mtu) }
	alias := psQuote(w.Alias)
	script := fmt.Sprintf("$v4=(Get-NetIPInterface -InterfaceAlias %s -AddressFamily IPv4 | Select-Object -First 1).NlMtuBytes; $v6=(Get-NetIPInterface -InterfaceAlias %s -AddressFamily IPv6 | Select-Object -First 1).NlMtuBytes; try { Set-NetIPInterface -InterfaceAlias %s -AddressFamily IPv4 -NlMtuBytes %d; Set-NetIPInterface -InterfaceAlias %s -AddressFamily IPv6 -NlMtuBytes %d } catch { if ($v4) { Set-NetIPInterface -InterfaceAlias %s -AddressFamily IPv4 -NlMtuBytes $v4 }; if ($v6) { Set-NetIPInterface -InterfaceAlias %s -AddressFamily IPv6 -NlMtuBytes $v6 }; throw }", alias, alias, alias, mtu, alias, mtu, alias, alias)
	_, err := w.command(ctx, script)
	return err
}

func (w *WindowsAdapter) AddAddress(ctx context.Context, prefix netip.Prefix) error {
	if !prefix.IsValid() { return fmt.Errorf("winroute: invalid address prefix") }
	family := "IPv4"; if prefix.Addr().Is6() { family = "IPv6" }
	script := fmt.Sprintf("$existing=Get-NetIPAddress -IPAddress %s -ErrorAction SilentlyContinue; if ($existing) { throw 'Refusing to add an IP address that is already assigned on this host' }; New-NetIPAddress -InterfaceAlias %s -AddressFamily %s -IPAddress %s -PrefixLength %d -PolicyStore ActiveStore | Out-Null", psQuote(prefix.Addr().String()), psQuote(w.Alias), family, psQuote(prefix.Addr().String()), prefix.Bits())
	_, err := w.command(ctx, script); return err
}
func (w *WindowsAdapter) RemoveAddress(ctx context.Context, prefix netip.Prefix) error {
	if !prefix.IsValid() { return fmt.Errorf("winroute: invalid address prefix") }
	script := fmt.Sprintf("Get-NetIPAddress -InterfaceAlias %s -IPAddress %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false -PolicyStore ActiveStore", psQuote(w.Alias), psQuote(prefix.Addr().String()))
	_, err := w.command(ctx, script); return err
}

func (w *WindowsAdapter) AddEndpointRoute(ctx context.Context, prefix netip.Prefix) error {
	if !prefix.IsValid() { return fmt.Errorf("winroute: invalid endpoint route") }
	ip := prefix.Addr().String()
	script := fmt.Sprintf("Find-NetRoute -RemoteIPAddress %s | Select-Object -First 1 InterfaceIndex,NextHop | ConvertTo-Json -Compress", psQuote(ip))
	out, err := w.command(ctx, script); if err != nil { return err }
	var route physicalRoute
	if err := json.Unmarshal(out, &route); err != nil || route.InterfaceIndex <= 0 || route.NextHop == "" {
		return fmt.Errorf("winroute: cannot find physical route to peer endpoint %s", ip)
	}
	script = fmt.Sprintf("$existing=Get-NetRoute -DestinationPrefix %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue; if ($existing) { throw 'Refusing to replace an existing active endpoint route' }; New-NetRoute -DestinationPrefix %s -InterfaceIndex %d -NextHop %s -PolicyStore ActiveStore | Out-Null", psQuote(prefix.String()), psQuote(prefix.String()), route.InterfaceIndex, psQuote(route.NextHop))
	if _, err := w.command(ctx, script); err != nil { return err }
	w.mu.Lock(); w.endpointRoutes[prefix] = route; w.mu.Unlock()
	return nil
}
func (w *WindowsAdapter) RemoveEndpointRoute(ctx context.Context, prefix netip.Prefix) error {
	w.mu.Lock(); route, ok := w.endpointRoutes[prefix]; w.mu.Unlock()
	if !ok { return nil }
	script := fmt.Sprintf("Remove-NetRoute -DestinationPrefix %s -InterfaceIndex %d -NextHop %s -Confirm:$false -ErrorAction SilentlyContinue", psQuote(prefix.String()), route.InterfaceIndex, psQuote(route.NextHop))
	if _, err := w.command(ctx, script); err != nil { return err }
	w.mu.Lock(); delete(w.endpointRoutes, prefix); w.mu.Unlock()
	return nil
}

func (w *WindowsAdapter) AddTunnelRoute(ctx context.Context, prefix netip.Prefix) error {
	if !prefix.IsValid() { return fmt.Errorf("winroute: invalid tunnel route") }
	index, err := w.interfaceIndex(ctx, prefix.Addr()); if err != nil { return err }
	nextHop := "0.0.0.0"; if prefix.Addr().Is6() { nextHop = "::" }
	script := fmt.Sprintf("$existing=Get-NetRoute -DestinationPrefix %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue; if ($existing) { throw 'Refusing to replace an existing active tunnel route' }; New-NetRoute -DestinationPrefix %s -InterfaceIndex %d -NextHop %s -PolicyStore ActiveStore | Out-Null", psQuote(prefix.String()), psQuote(prefix.String()), index, psQuote(nextHop))
	if _, err := w.command(ctx, script); err != nil { return err }
	w.mu.Lock(); w.tunnelRoutes[prefix] = index; w.mu.Unlock()
	return nil
}
func (w *WindowsAdapter) RemoveTunnelRoute(ctx context.Context, prefix netip.Prefix) error {
	w.mu.Lock(); index, ok := w.tunnelRoutes[prefix]; w.mu.Unlock()
	if !ok { return nil }
	nextHop := "0.0.0.0"; if prefix.Addr().Is6() { nextHop = "::" }
	script := fmt.Sprintf("Remove-NetRoute -DestinationPrefix %s -InterfaceIndex %d -NextHop %s -Confirm:$false -ErrorAction SilentlyContinue", psQuote(prefix.String()), index, psQuote(nextHop))
	if _, err := w.command(ctx, script); err != nil { return err }
	w.mu.Lock(); delete(w.tunnelRoutes, prefix); w.mu.Unlock()
	return nil
}

func (w *WindowsAdapter) SetDNS(ctx context.Context, servers []netip.Addr) error {
	previous, err := w.CurrentDNS(ctx)
	if err != nil { return fmt.Errorf("winroute: snapshot DNS before update: %w", err) }
	if err := w.setDNS(ctx, servers); err != nil {
		if rollbackErr := w.setDNS(ctx, previous); rollbackErr != nil {
			return fmt.Errorf("%w (DNS rollback also failed: %v)", err, rollbackErr)
		}
		return err
	}
	return nil
}

func (w *WindowsAdapter) setDNS(ctx context.Context, servers []netip.Addr) error {
	quoted := make([]string, 0, len(servers))
	for _, ip := range servers {
		if !ip.IsValid() { return fmt.Errorf("winroute: invalid DNS address") }
		quoted = append(quoted, psQuote(ip.String()))
	}
	var script string
	if len(quoted) == 0 {
		script = fmt.Sprintf("Set-DnsClientServerAddress -InterfaceAlias %s -ResetServerAddresses", psQuote(w.Alias))
	} else {
		script = fmt.Sprintf("Set-DnsClientServerAddress -InterfaceAlias %s -ServerAddresses @(%s)", psQuote(w.Alias), strings.Join(quoted, ","))
	}
	_, err := w.command(ctx, script)
	return err
}


// VerifyPlan checks that the active interface still contains the network
// state applied by the transaction. It is read-only and does not repair drift.
func (w *WindowsAdapter) VerifyPlan(ctx context.Context, plan Plan) error {
	alias := psQuote(w.Alias)
	script := fmt.Sprintf("$a=Get-NetAdapter -Name %s -ErrorAction SilentlyContinue; $i=Get-NetIPInterface -InterfaceAlias %s -AddressFamily IPv4 -ErrorAction SilentlyContinue | Select-Object -First 1; $dns=@(Get-DnsClientServerAddress -InterfaceAlias %s -ErrorAction SilentlyContinue | ForEach-Object { $_.ServerAddresses }); $ips=@(Get-NetIPAddress -InterfaceAlias %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue | ForEach-Object { $_.IPAddress + '/' + $_.PrefixLength }); $routes=@(Get-NetRoute -InterfaceAlias %s -PolicyStore ActiveStore -ErrorAction SilentlyContinue | ForEach-Object { $_.DestinationPrefix }); $wantDNS=@(%s); $wantIPs=@(%s); $wantRoutes=@(%s); $wantRoutes += @(%s); $dnsOK=($wantDNS.Count -eq 0 -or (@($wantDNS | Where-Object { $dns -contains $_ }).Count -eq $wantDNS.Count)); $ipOK=(@($wantIPs | Where-Object { $ips -contains $_ }).Count -eq $wantIPs.Count); $routeOK=(@($wantRoutes | Where-Object { $routes -contains $_ }).Count -eq $wantRoutes.Count); [pscustomobject]@{adapter=($null -ne $a -and $a.Status -eq 'Up'); mtu=($null -ne $i -and $i.NlMtuBytes -eq %d); dns=$dnsOK; addresses=$ipOK; routes=$routeOK} | ConvertTo-Json -Compress",
		alias, alias, alias, alias, alias,
		psArrayAddrs(plan.DNS), psArrayPrefixes(plan.Addresses), psArrayPrefixes(plan.TunnelRoutes), psArrayPrefixes(plan.EndpointRoutes), plan.MTU)
	out, err := w.command(ctx, script)
	if err != nil { return fmt.Errorf("winroute: query active tunnel health: %w", err) }
	var state struct { Adapter bool `json:"adapter"`; MTU bool `json:"mtu"`; DNS bool `json:"dns"`; Addresses bool `json:"addresses"`; Routes bool `json:"routes"` }
	if err := json.Unmarshal(out, &state); err != nil { return fmt.Errorf("winroute: parse active tunnel health: %w", err) }
	var failed []string
	if !state.Adapter { failed = append(failed, "Wintun adapter is missing or down") }
	if !state.MTU { failed = append(failed, "interface MTU differs from tunnel plan") }
	if !state.DNS { failed = append(failed, "configured DNS servers are missing") }
	if !state.Addresses { failed = append(failed, "one or more tunnel addresses are missing") }
	if !state.Routes { failed = append(failed, "one or more tunnel routes are missing") }
	if len(failed) > 0 { return fmt.Errorf("winroute: active tunnel network drift: %s", strings.Join(failed, "; ")) }
	return nil
}

func psArrayAddrs(items []netip.Addr) string {
	values := make([]string, 0, len(items))
	for _, item := range items { values = append(values, psQuote(item.String())) }
	return "@(" + strings.Join(values, ",") + ")"
}
func psArrayPrefixes(items []netip.Prefix) string {
	values := make([]string, 0, len(items))
	for _, item := range items { values = append(values, psQuote(item.String())) }
	return "@(" + strings.Join(values, ",") + ")"
}

 // PhysicalNetworkSignature captures the selected physical default routes,
// including gateways. It detects DHCP/gateway changes even when Windows keeps
// the same interface index (for example, reconnecting Wi-Fi to another AP).
func (w *WindowsAdapter) PhysicalNetworkSignature(ctx context.Context) (string, error) {
    query := func(prefix string) (string, error) {
        script := fmt.Sprintf("(Get-NetRoute -DestinationPrefix %s -PolicyStore ActiveStore | Where-Object { $_.InterfaceAlias -ne %s } | Sort-Object RouteMetric | Select-Object -First 1 InterfaceIndex,NextHop,RouteMetric,InterfaceAlias | ConvertTo-Json -Compress)", psQuote(prefix), psQuote(w.Alias))
        out, err := w.command(ctx, script)
        if err != nil { return "", err }
        trimmed := strings.TrimSpace(string(out))
        if trimmed == "" || trimmed == "null" { return "none", nil }
        var route struct {
            InterfaceIndex uint32
            NextHop string
            RouteMetric uint32
            InterfaceAlias string
        }
        if err := json.Unmarshal(out, &route); err != nil {
            return "", fmt.Errorf("winroute: parse physical route %s: %w", prefix, err)
        }
        if route.InterfaceIndex == 0 { return "", fmt.Errorf("winroute: physical route %s has no interface index", prefix) }
        return fmt.Sprintf("%d|%s|%d|%s", route.InterfaceIndex, route.NextHop, route.RouteMetric, route.InterfaceAlias), nil
    }
    v4, err := query("0.0.0.0/0")
    if err != nil { return "", err }
    v6, err := query("::/0")
    if err != nil { return "", err }
    if v4 == "none" && v6 == "none" { return "", fmt.Errorf("winroute: no active physical default route") }
    return "v4:"+v4+";v6:"+v6, nil
}

// PhysicalInterfaceIndices returns the currently preferred default-route
 // interface for each address family. It must be called before tunnel routes
 // are installed, while the host's original default routes are still active.
 func (w *WindowsAdapter) PhysicalInterfaceIndices(ctx context.Context) (uint32, uint32, error) {
  query := func(prefix string) (uint32, error) {
   script := fmt.Sprintf("(Get-NetRoute -DestinationPrefix %s -PolicyStore ActiveStore | Where-Object { $_.InterfaceAlias -ne %s } | Sort-Object RouteMetric | Select-Object -First 1 -ExpandProperty InterfaceIndex) | ConvertTo-Json -Compress", psQuote(prefix), psQuote(w.Alias))
   out, err := w.command(ctx, script)
   if err != nil { return 0, err }
   trimmed := strings.TrimSpace(string(out))
   if trimmed == "" || trimmed == "null" { return 0, nil }
   var index uint32
   if err := json.Unmarshal(out, &index); err != nil {
    return 0, fmt.Errorf("winroute: parse physical interface for default route %s: %w", prefix, err)
   }
   return index, nil
  }
  v4, err := query("0.0.0.0/0")
  if err != nil { return 0, 0, err }
  v6, err := query("::/0")
  if err != nil { return 0, 0, err }
  if v4 == 0 && v6 == 0 { return 0, 0, fmt.Errorf("winroute: no active default route found") }
  return v4, v6, nil
 }
