# Changelog

All notable changes to this project are documented here.

## Unreleased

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
