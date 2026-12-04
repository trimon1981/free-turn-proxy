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

## Desktop application shell

The repository also contains a first WPF desktop shell in `windows/FreeTurn.Desktop`. The Windows CI workflow publishes it as a self-contained .NET 8 application and includes it in the distribution ZIP. It currently provides configuration-file selection, a Wintun prerequisite check, elevated tunnel process launch, live stdout/stderr event logging, and a graceful `stop` command over the child process standard input. The desktop host requests Administrator rights through its application manifest. It can import v1 `freeturn://` share links, validate the resulting client JSON with the Go core before saving, keep a local profile list encrypted with Windows DPAPI (CurrentUser), select and delete profiles, and export/import encrypted `.ftbackup` archives (merge or replace). DPAPI backups are tied to the Windows user context and are not portable as plaintext backups to another user or PC. If an imported share link includes an embedded WG/AWG configuration, the GUI can extract it to a temporary runtime file and launch the experimental direct tunnel. Profiles without embedded WG/AWG configuration are stored but cannot yet be connected through the Windows UI. This is not Android feature parity: the connection workflow still uses the experimental direct wg-quick tunnel executable described above, not the Android TURN relay session. The GUI reports connected only after the tunnel process emits its connected status.

## Current limitations

- The application currently accepts a wg-quick style configuration file; it
  does not yet import Android app subscriptions, QR codes, or APK app state.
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
- The current GUI is only a first shell: no profile database, Android `freeturn://` link/QR import, full relay-mode orchestration, SSH server setup/management, split-tunnel process rules, backup/restore, auto-update, Windows service, or secure credential store is implemented yet.

Do not use this build for sensitive traffic until runtime tests confirm tunnel
handshake, IPv4/IPv6 routing, DNS behavior, reconnect, shutdown rollback, and
packet-level leak behavior on a real Windows host.
