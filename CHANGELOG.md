# Changelog

All notable changes to this project are documented here.

## Unreleased

## [1.3.3] - 2026-12-08

### Fixed

- Keep status requests responsive while a tunnel starts, stops, or recovers. A slow network operation no longer makes the GUI display a false IPC `i/o timeout`.
- Pause background status polling during user operations, discard late responses, and show the connecting/disconnecting state immediately.

## [1.3.2] - 2026-12-08

### Fixed

- Use bundled official Xray 26.11.9 for REALITY/TCP and REALITY/gRPC, retaining the hybrid key share and fragmenting ClientHello for networks that drop large handshakes.
- Keep the local sing-box to Xray connection on loopback for working TCP and UDP; bind the remote transport to the physical interface to avoid TUN routing loops.
- Restart failed REALITY child processes and recover when the default interface changes. Close the child with its helper using a Windows Job object.

### Added

- Verify pinned runtime archive and executable hashes, repair the extraction cache, and pass credentials through stdin rather than a runtime configuration file.
- Portable profile-file import, optional immediate connection, and a separate data directory for isolated checks. Refresh an already enabled Windows startup entry after an update.
- Real local REALITY TCP/UDP and child recovery tests, plus an opt-in live server check.

### Security

- Update sing-box to 1.14.6, Go to 1.26.11, and audited Go/frontend dependencies. REALITY does not hide a datacenter exit IP from visited websites.

## [1.3.1] - 2026-08-25

### Added

- Isolated direct browser workspaces for selected tabs, including sites such as Twitch that should bypass the VPN regardless of their top-level domain.
- Separate loopback-only mixed proxies for forced VPN and forced direct browser windows, with independent Chromium/Firefox profiles so the routes cannot be accidentally reused.

### Security

- Updated the pinned Go toolchain to 1.26.6, including standard-library fixes reported by `govulncheck` for Go 1.26.5.

## [1.3.0] - 2026-08-25

### Added

- Dedicated Apps tab with executable icons, visible-window and all-process views, child PID grouping, search, and per-app Direct/VPN/Default routing controls.
- Two TUN policies: VPN by default with exclusions, or direct by default with VPN only for selected applications.
- Isolated VPN browser workspaces for Chrome, Edge, Brave, Vivaldi, and Firefox, with a user-selected group of tabs routed through a loopback-only SOCKS5 proxy.
- VLESS HTTP/H2 and HTTPUpgrade transport import, editing, validation, and sing-box configuration support.
- Full-tunnel profile testing and one-click selection of the fastest working profile.

### Fixed

- Application rules now match both the canonical Win32 process path and executable name, covering Chromium child processes and avoiding silent exclusion misses.
- Synthetic connectivity checks run concurrently and no longer mark a tunnel unstable while real application traffic is flowing.
- Degraded state now requires two consecutive failed check/reset cycles; gRPC sessions use keepalive to detect half-open paths earlier.
- The local browser/system proxy uses a stable loopback-only port across reconnects.

## [1.2.4] - 2026-08-25

### Fixed

- Health monitoring now resets cached sing-box connections and retries before reporting an unstable tunnel, recovering half-open gRPC/TCP sessions without restarting the TUN interface.

## [1.2.3] - 2026-08-09

### Fixed

- Restored VLESS REALITY connectivity with Xray servers that enforce the 26.3.27 minimum client version.

## [1.2.2] - 2026-08-09

### Fixed

- Connection startup and health monitoring no longer reject a working tunnel solely because one connectivity-check endpoint is blocked or returns an access-control response.
- Updated gRPC to 1.82.1 to address GO-2026-6061 reported by the release audit.
- Updated the locked Nano ID and PostCSS packages to versions without the vulnerabilities reported by npm audit.

## [1.2.1] - 2026-07-26

### Added

- Toggle for routing Russian sites and service domains outside the VPN in both system-proxy and TUN modes.

### Fixed

- Russian service bypass now works in TUN mode, including applications that use encrypted DNS.
- Latency keeps sub-millisecond precision and no longer renders successful zero-rounded results as `undefined`.

## [1.2.0] - 2026-07-25

### Added

- In-app direct-application picker with a searchable list of visible Windows apps, refresh, and manual `.exe` browsing.

## [1.1.0] - 2026-07-25

### Added

- Optional TUN mode for routing all Windows traffic through the selected profile.
- Per-application split tunneling with an executable picker and persisted direct-routing rules.
- On-demand UAC elevation limited to the background TUN helper.

## [1.0.1] - 2026-07-20

### Added

- Authenticated SOCKS5 profiles and clipboard import for `socks5://` and `host:port:user:password`.
- A real connectivity check before enabling the Windows system proxy.
- Connection health monitoring every 10 seconds with recovery and degraded states.
- A per-user single-instance mutex that restores the existing tray window on repeated launches.
- Parent-process monitoring so portable core helpers do not survive the GUI unexpectedly.
- Versioned build artifacts that do not overwrite a running client.

### Changed

- Simplified proxy-only interface with compact connection metrics and country flags.
- Latency now reports median TCP connection time instead of a full tunnel HTTP request.
- Selected Russian sites bypass the proxy and continue to use the direct connection.
- Diagnostics now redact SOCKS5 URLs and compact proxy credentials.

### Fixed

- Restored stale Windows proxy settings after core failures.
- Prevented a non-functional SOCKS5 endpoint from being displayed as connected.

## [1.0.0] - 2026-07-18

- Initial public Windows x64 release with VLESS, subscriptions, system proxy mode, tray support, DPAPI storage, latency testing, traffic statistics, and RU/EN localization.
