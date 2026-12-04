# FreeTurn Windows port — build handoff

This branch is a staging branch for a Windows port of the FreeTurn tunnel.

## Important status

This is a work-in-progress port, not a released or verified Windows VPN client. The Android APK cannot be repackaged into a native Windows executable. The Windows host needs a native Wintun interface, route and DNS management, and careful cleanup on shutdown.

## Toolchain

The upstream module currently declares Go 1.27.4 in go.mod. CI must use that exact toolchain.

## Build and verification goals

A Windows runner should:
1. Check out this branch.
2. Install Go 1.27.4.
3. Run gofmt checks.
4. Parse PowerShell scripts.
5. Run Go unit tests and go vet.
6. Build a Windows amd64 executable.
7. Package the executable and scripts as a workflow artifact.

A successful compilation is not proof that VPN traffic, DNS, IPv4/IPv6 routing, or leak protection work correctly. Those require runtime tests on a Windows machine with the Wintun driver and a controlled test configuration.

## Safety notes

- Do not merge this branch into master until the code has passed review and real Windows runtime tests.
- A global Windows Firewall kill switch can block unrelated applications. It must remain opt-in, with a tested recovery procedure.
- Do not put VPN credentials, private keys, or real user configs in this repository.
- Never claim the Windows client is leak-proof without packet-level verification.
