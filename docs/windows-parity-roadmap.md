# Windows desktop parity plan

## Goal

Build a native Windows desktop application that reproduces the user-facing connection and management workflows of the Android FreeTurn app while reusing the existing Go core. This is a staged engineering plan, not a claim that the current Windows tunnel executable already provides parity.

## Android feature inventory

The Android source baseline is `hackdiaz-dev/turn-proxy-android` at commit `8ed7902712377fcade9eb45c3ab65a6c8f79a637`.

The inspected application includes:

- Server profiles, active-server selection, manual profile creation, QR and `freeturn://` link import, and self-hosted server setup over SSH.
- Relay/direct provider configuration, TURN transport and stream count, obfuscation, UDP/TCP proxy modes, KCP tuning, DNS settings, WireGuard/AmneziaWG tunnel configuration and MTU.
- Start/stop lifecycle, connection state, traffic counters, logs, and recovery/restart orchestration.
- Split tunneling rules, shared split-tunnel settings, server switching, and connection sharing/revocation.
- Encrypted settings backup/restore, app preferences, themes, and other Android-specific UI integrations.
- VK session/authentication support used by the proxy core.

The Android implementation is not just a wrapper around a standalone WireGuard configuration. Its `ProxyEngine` calls the Go `mobile` API with a generated `ClientConfigJson`; tunnel mode passes a platform TUN file descriptor to `Mobile.StartTunnel`, and the host protects the core's sockets so TURN/control traffic does not loop back into the tunnel.

## Current Windows branch status

The `windows-port` branch now contains an experimental WPF desktop shell and a Windows host for the Go mobile TURN session:

- Wintun-backed packet I/O and AWG device integration with transactional Windows address/route/DNS/MTU setup and rollback.
- `freeturn://` profile import/validation, DPAPI-protected profile storage and encrypted backup/restore.
- Native TURN session startup through the Go mobile API, stdin control for stop/reconnect/VK session handoff, and transient relay retry/backoff.
- Read-only network health checks, conservative recovery of routes owned by the live tunnel instance, physical-uplink change detection, and DNS ownership-aware restoration.
- VK session DPAPI protection, WPF connection controls, Windows diagnostics, persistent redacted logs and log export.
- Windows amd64 packaging and CI workflow.

These features are implemented in the branch but are not yet a release-quality product. Real-host routing, traffic, reconnect, rollback, sleep/resume, DNS/IPv6 leak behavior and WPF build/runtime still require successful Windows CI and hands-on Windows 10/11 validation.

Split-tunnel status is deliberately narrower: the route planner sends only the configured WireGuard/AWG `AllowedIPs` through Wintun (including safe /1 expansion for default routes). This is network-prefix routing, not per-application split tunneling. There is no Windows Filtering Platform (WFP) application-identity policy engine in the branch yet; the UI must not imply that Android package-based app rules are already supported.

## Target Windows architecture

1. **Core adapter**
   - Reuse the Go core's public mobile/session/config APIs where their contracts are platform-neutral.
   - Add a Windows host adapter for Wintun packet I/O and socket exclusion/protection.
   - Keep Android-specific JNI, `VpnService`, package-name split rules and Android lifecycle code out of the Windows layer.
   - Do not silently downgrade a requested tunnel/transport mode when Windows support is missing.

2. **Desktop shell**
   - Windows-native desktop window and tray lifecycle.
   - Connection status, connect/disconnect, selected profile, traffic and log views.
   - Startup elevation/service integration only where required, with explicit consent and recoverable uninstall/cleanup.
   - Secure credential storage using Windows DPAPI/Credential Manager; never store private keys in plaintext logs.

3. **Profiles and configuration**
   - Import and validate `freeturn://` links, QR payloads (image/file import), and supported configuration files.
   - Preserve Android core JSON field names and validation rules.
   - Profile editing for provider, TURN transport, relay links, obfuscation, KCP, DNS and WG/AWG tunnel settings.
   - Encrypted export/import with a documented cross-platform backup format.

4. **Server management**
   - Port the profile model and server control protocol.
   - SSH setup, host-key verification, install/status/restart operations and server option synchronization.
   - Sharing links, user access management and revocation, subject to server API compatibility.

5. **Windows networking**
   - Full-tunnel and split-tunnel policy using Windows interface/route APIs.
   - Process-based split tunneling only if implemented safely and documented; Android package-based rules cannot be copied literally to Windows.
   - DNS/IPv4/IPv6 leak tests, endpoint pinning, reconnect, sleep/resume, network handover and rollback.
   - Optional kill switch only after failure-mode testing proves it does not strand connectivity.

## Milestones and acceptance criteria

### M1 — Core parity contract
- Document and test conversion between Android `ClientConfig`, core `ClientJSON`, and Windows runtime configuration.
- Verify each supported mode against the same test vectors as the Android app.
- Explicitly report unsupported modes; no silent fallback.

### M2 — Real Windows core session
- Run the actual TURN relay/session core on Windows, not only the direct AWG backend.
- Implement the Windows TUN packet bridge and protect/exclude core sockets from the tunnel.
- Verify connect, handshake/session state, bidirectional traffic counters, stop and cleanup on a physical Windows host.

### M3 — Desktop connection shell
- Deliver a Windows GUI with profile selection, connect/disconnect, status, logs and traffic.
- Persist profiles safely and recover from process restart.

### M4 — Profile workflows
- Link/QR import, manual profile editing, DNS/transport/obfuscation/KCP/WG-AWG settings, backup/restore.

### M5 — Server workflows
- SSH setup and server management, share/revoke flows, and server synchronization.

### M6 — Network safety and release
- Split tunneling, DNS/IPv6 handling, network handover, startup/service lifecycle and security review.
- Run an explicit Windows 10/11 test matrix on real hosts and publish known limitations.

## Release gate

Do not call the Windows app feature-complete until M2–M6 have passed their acceptance criteria. A successful cross-compile or CI unit-test run does not prove a working VPN tunnel, leak protection, or parity with Android.
