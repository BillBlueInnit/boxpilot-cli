# Compatibility and verification

This is a development build. The converter handles common URI variants of VLESS, VMess, Trojan, Shadowsocks, Hysteria, Hysteria2, TUIC, AnyTLS, SOCKS, HTTP(S), SSH and WireGuard. It recognizes the corresponding common Clash structures and imports selected native sing-box outbounds and endpoints. Raw share links can be re-exported directly. Generated links cannot represent every native extension. Chained detours, SSR and unsupported transports are skipped. Private SSH keys are not exported. Validate imported settings with the actual core.

The runtime checks for sing-box 1.12 or later. Real checks in this workspace used 1.14.11 on Windows amd64 and Alpine Linux amd64. Other versions need independent testing. TUN stack generation treats 1.15 separately. The managed downloader checks the official asset size and SHA-256 and selects the musl variant on musl Linux. It installs the main executable only. Optional native libraries such as libcronet require a system-managed core.

| Surface | Verification |
|---|---|
| Windows amd64 | Real core start, attach, online selection, mode, invalid candidate, stop and TUN config check. No host proxy, startup, task or driver changes made |
| Linux amd64 | Headless QEMU guest without an external NIC. TProxy priority, nft and iptables-nft, dual-stack private DNS, HTTP CONNECT, inbound TCP replies on a nonstandard port, timeout, crash and policy conflicts. TUN fallback and interface removal tested separately |
| Linux arm64, Windows arm64, FreeBSD amd64, OpenBSD amd64 | Cross-build only. BSD requires a separately installed compatible core |
| Deployment | Service managers, Docker restart, signed releases and external provider interoperability still require staging validation |

Known limits include untranslated technical prompts, no full-screen visual route editor, no automatic exit-country lookup, and no automatic rollback timer for TUN. The current network guard stays active for the lifetime of TProxy, including systemd launches. Its recovery is limited to recorded rules. Preset service domains are maintained locally. GeoSite/GeoIP and ad-block sets require `bp update`. The settings rollback is one snapshot, separate from file edits. Use external backups before upgrades.
