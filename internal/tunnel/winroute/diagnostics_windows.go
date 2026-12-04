//go:build windows

package winroute

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type Diagnostics struct {
	Administrator bool `json:"administrator"`
	PowerShell bool `json:"powershell"`
	NetTCPIP bool `json:"net_tcpip"`
	Interface bool `json:"interface_present"`
	Alias string `json:"interface_alias"`
	Notes []string `json:"notes,omitempty"`
}

type commandRunner func(context.Context, string) ([]byte, error)

// DiagnoseWindows checks prerequisites without changing host network settings.
// The Wintun interface may not exist until the tunnel backend creates it.
func DiagnoseWindows(ctx context.Context, alias string) (Diagnostics, error) {
	return diagnoseWindows(ctx, alias, runPowerShell)
}

func diagnoseWindows(ctx context.Context, alias string, run commandRunner) (Diagnostics, error) {
	alias = strings.TrimSpace(alias)
	if alias == "" { return Diagnostics{}, fmt.Errorf("winroute: interface alias is required") }
	script := fmt.Sprintf("$ErrorActionPreference='Stop'; $principal=New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent()); $admin=$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator); $cmdlets=@('Get-NetIPInterface','Find-NetRoute','New-NetRoute','Remove-NetRoute','Set-DnsClientServerAddress','Get-DnsClientServerAddress','Get-NetAdapter'); $missing=@($cmdlets | Where-Object { -not (Get-Command $_ -ErrorAction SilentlyContinue) }); $adapter=Get-NetAdapter -Name %s -ErrorAction SilentlyContinue; [pscustomobject]@{administrator=[bool]$admin; powershell=$true; net_tcpip=($missing.Count -eq 0); interface_present=($null -ne $adapter); interface_alias=%s; missing_cmdlets=$missing} | ConvertTo-Json -Compress", psQuote(alias), psQuote(alias))
	out, err := run(ctx, script)
	if err != nil { return Diagnostics{}, fmt.Errorf("winroute: Windows diagnostics: %w", err) }
	var raw struct {
		Administrator bool `json:"administrator"`
		PowerShell bool `json:"powershell"`
		NetTCPIP bool `json:"net_tcpip"`
		Interface bool `json:"interface_present"`
		Alias string `json:"interface_alias"`
		Missing []string `json:"missing_cmdlets"`
	}
	if err := json.Unmarshal(out, &raw); err != nil { return Diagnostics{}, fmt.Errorf("winroute: parse diagnostics: %w", err) }
	report := Diagnostics{Administrator:raw.Administrator, PowerShell:raw.PowerShell, NetTCPIP:raw.NetTCPIP, Interface:raw.Interface, Alias:raw.Alias}
	if !report.Administrator { report.Notes = append(report.Notes, "Запустите PowerShell от имени администратора.") }
	if !report.NetTCPIP { report.Notes = append(report.Notes, "Не найдены необходимые команды NetTCPIP: "+strings.Join(raw.Missing, ", ")) }
	if !report.Interface { report.Notes = append(report.Notes, "Интерфейс FreeTurn пока не найден; он должен появиться при создании Wintun.") }
	return report, nil
}
