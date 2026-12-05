# FreeTurn native Windows tunnel client

This is an experimental Windows-only tunnel host. It is not the Android APK
and it is not yet a release-quality VPN client.

## Build

On a Windows amd64 machine with Go 1.27.4:

```powershell
go build -o free-turn-proxy-windows-tunnel.exe ./cmd/windows-tunnel
```

The Windows CI workflow builds this executable as
`free-turn-proxy-windows-tunnel-amd64.exe`.

## Read-only diagnostics

Before connecting, run a non-mutating prerequisite check from an elevated PowerShell:

```powershell
.\\free-turn-proxy-windows-tunnel.exe -check
```

It reports administrator status, availability of required NetTCPIP cmdlets, and
whether the `FreeTurn` adapter already exists. The adapter may be absent before
the first tunnel start; that alone is not a failure.

## Windows distribution ZIP

The CI job assembles `free-turn-proxy-windows-amd64.zip` with the native
tunnel executable, the official AMD64 `wintun.dll`, its license, a sample
configuration, and an elevated PowerShell launcher. The Wintun 0.14.1 archive
is downloaded from wintun.net and its published SHA-256 is verified before
the DLL is included. The DLL is distributed unchanged.

Extract the ZIP to a folder, copy `tunnel.conf.example` to `tunnel.conf`,
edit it with the credentials and endpoint supplied by your VPN provider, then
run `Start-FreeTurn.ps1`. Windows will request Administrator approval.
Alternatively, follow the manual steps below.

## Run

1. Install the Wintun driver from a trusted official distribution.
2. Open PowerShell as Administrator.
3. Save a WireGuard/AmneziaWG configuration to a local file. Protect this file:
   it contains the private key.
4. Run:

```powershell
.\free-turn-proxy-windows-tunnel.exe -config .\tunnel.conf
```

Press Ctrl+C to disconnect. The client attempts to restore the previous Wintun
DNS and MTU and remove the addresses and routes it added.

To run an imported FreeTurn client JSON profile (the same format produced by
the freeturn:// share-link importer), use:

```powershell
.\free-turn-proxy-windows-tunnel-amd64.exe -client-json .\profile.json
```

The native runner starts the TURN session and its embedded WG/AWG device over
Wintun. Type `stop` or press Ctrl+C to disconnect. The JSON profile contains
account and relay configuration; keep it private.

## Desktop application shell

The desktop app writes a rolling diagnostic log to `%LOCALAPPDATA%\\FreeTurn\\logs\\freeturn.log` (2 MiB maximum plus one rotated file) and provides an export button. Cookie/authorization values, private-key fields, passwords, API/client secrets, and common URL token parameters are redacted before display and persistence. A lightweight .NET smoke-test project covers representative header, JSON, key-value, and URL cases and runs in the Windows CI workflow. Review exported diagnostics before sharing them: redaction is a safeguard, not a guarantee that every provider-specific secret format is recognized.

The repository also contains a first WPF desktop shell in `windows/FreeTurn.Desktop`. The Windows CI workflow publishes it as a self-contained .NET 8 application and includes it in the distribution ZIP. It currently provides configuration-file selection, a Wintun prerequisite check, elevated tunnel process launch, live stdout/stderr event logging, and a graceful `stop` command over the child process standard input. The desktop host requests Administrator rights through its application manifest. It can import v1 `freeturn://` share links, validate the resulting client JSON with the Go core before saving, keep a local profile list encrypted with Windows DPAPI (CurrentUser), select and delete profiles, and export/import encrypted `.ftbackup` archives (merge or replace). DPAPI backups are tied to the Windows user context and are not portable as plaintext backups to another user or PC. An embedded WG/AWG configuration in a share link is the inner device tunnel carried by the FreeTurn TURN session; it must not be launched as a standalone WireGuard tunnel because that bypasses the relay. The Windows native runner now exposes `-client-json` to start the actual `mobile.StartTunnel` TURN session with a native Wintun sentinel. On Windows, the mobile tunnel lifecycle delegates Wintun route/DNS setup and teardown to `winvpn.Manager`, using the same AWG backend and in-memory packet pipe as the TURN session. The WPF shell can launch the selected saved FreeTurn profile through this runner. Profile JSON is sent to the child process over redirected stdin as a base64 envelope; imported profiles are also validated through stdin. The desktop app no longer creates plaintext temporary profile files for profile validation or connection startup. It also exposes a reconnect command that asks the mobile session to recreate TURN allocations without tearing down the Wintun device. Transient relay errors now trigger automatic retry with exponential backoff capped at 30 seconds; fatal provider errors such as no usable streams still stop the session. While connected, the Windows runner performs a read-only network health check every 15 seconds and reports changes to Wintun adapter state, MTU, DNS, tunnel addresses, or routes in the desktop log. When a check detects drift, the runner attempts a conservative route-only recovery: it can recreate only endpoint/tunnel routes recorded as created by the current live adapter instance, and refuses to overwrite any route that now exists with different ownership. DNS is restored on disconnect only if the current resolver list still matches the DNS list applied by this tunnel; if the user or Windows changes DNS during the session, that newer value is preserved. DNS, interface addresses and MTU are never automatically repaired during health checks; unresolved drift remains a warning. Ownership is intentionally not guessed after a process restart. This is an initial integration: when the core requests VK authentication, the desktop UI accepts a manually supplied VK Cookie header and optional User-Agent and forwards it to the child process through stdin (base64-encoded; never written to the app log). On Windows, the VK session file is now protected with DPAPI (CurrentUser); older plaintext session files are accepted once for migration and are rewritten encrypted on the next save. Session data remains tied to the current Windows user. Browser-based VK login/cookie capture is not implemented. Real-host routing, traffic, reconnect, and rollback behavior still require hands-on validation. The Windows network manager discovers the preferred physical IPv4/IPv6 default-route interfaces before applying tunnel routes. During its 15-second health cycle it compares the preferred physical IPv4/IPv6 default routes by interface index, gateway, route metric and interface alias (so a gateway change on the same Wi-Fi/Ethernet adapter is also detected). On change it repins only endpoint host routes owned by the current adapter instance, updates outbound socket interface binding, and requests TURN allocation reconnect without tearing down Wintun. If a replacement endpoint route cannot be installed, it attempts to restore the previous route and reports drift. The shared `netctl.Apply` hook pins outbound sockets to the physical interfaces (leaving listeners and loopback untouched). This behavior has passed cross-compilation and CI tests but has not yet been validated on a real Windows host. The separate manual configuration-file workflow remains a direct WG/AWG tunnel and is not a FreeTurn TURN session. This is not Android feature parity.

## Current limitations

- The standalone `-config` command accepts a wg-quick style configuration file; `-client-json` runs a saved FreeTurn TURN profile. Subscription UI, QR scanning, browser-based VK login/cookie capture, and APK app-state migration are not implemented.
- It creates a Wintun interface named `FreeTurn`; a conflicting existing
  interface or route can cause startup to fail.
- Run elevated. NetTCPIP operations require Administrator rights.
- The endpoint route and interface configuration are applied by PowerShell
  NetTCPIP cmdlets. The implementation still needs hands-on validation on
  supported Windows versions, including dual-stack DNS and multiple physical
  network adapters.
- There is no verified kill switch. Do not treat this client as leak-proof.
- If the process is forcibly terminated or the PC loses power, cleanup may not
  run. Inspect and restore network settings before reconnecting.
- QR scanning, subscription management, SSH/VPS setup, split-tunnel process rules, automatic updates, and Windows service integration remain outstanding.

Do not use this build for sensitive traffic until runtime tests confirm tunnel
handshake, IPv4/IPv6 routing, DNS behavior, reconnect, shutdown rollback, and
packet-level leak behavior on a real Windows host.
