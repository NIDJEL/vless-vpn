# Security Policy

## Supported versions

Security fixes are provided for the latest published release only.

| Version | Supported |
| --- | --- |
| 1.0.x | Yes |
| Older versions | No |

## Reporting a vulnerability

Do not open a public issue for a vulnerability or include live connection credentials in a report.

Use [GitHub private vulnerability reporting](https://github.com/NIDJEL/vless-vpn/security/advisories/new). Include:

- affected application version and Windows version;
- a concise description and reproduction steps;
- expected and actual behavior;
- sanitized logs, if relevant.

Never include VLESS UUIDs, complete connection links, subscription URLs or tokens, Reality keys, SOCKS5 credentials, or `%APPDATA%\Vless VPN\vault.dat`. If any credential has already been exposed, rotate it before submitting the report.

## Security boundaries

- The application is a per-user Windows system-proxy client, not a TUN VPN or a kill switch.
- Programs that ignore Windows proxy settings are outside the tunnel.
- SOCKS5 does not encrypt traffic between the client and the SOCKS5 server.
- Profiles are encrypted at rest with Windows DPAPI CurrentUser, but an attacker running as the same Windows user may access them.
- The local mixed proxy and controller listen only on loopback; the controller uses a random per-session secret.
