# Changelog

## 0.3.2

- Release builds for Linux **arm64** (tarball, `.deb`, `.rpm`,
  `.pkg.tar.zst`) on native GitHub arm64 runners, alongside amd64.
- Installer always downloads the release when piped (even if the current
  directory looks like a checkout); local builds strip the `v` prefix from the
  version shown in the UI.

## 0.3.1

- Redesigned the GUI into a flat editorial monochrome layout: matte black
  canvas, pure white typography, hairline dividers, generous whitespace, no
  gradients, cards, icons or glowing effects. Minimal black/white switch and
  text-only update action.

## 0.3.0

- Monochrome GUI in Happ's style: dark graphite background, white/silver glass
  cards, minimal black-and-white switch, clean settings rows.
- IPv6 support: bundled `ru_cidrs6.txt` (2,160 prefixes), `ip -6 route` bypass
  applied automatically when a physical IPv6 default route exists; separate
  `--list6` / `HAPP_RU_SPLIT_LIST6`; integration-tested in a network namespace.
- GUI: RU/EN localization (auto-detected, switchable), "Update list" button with
  last update date, desktop notifications via `notify-send`.
- `happ-ru-split doctor` diagnostics; optional `/etc/happ-ru-split.conf`
  (`EnvironmentFile`, `HAPP_RU_SPLIT_IFACE` override).
- Hardened systemd unit: `CAP_NET_ADMIN` only, `ProtectSystem=strict`,
  `PrivateTmp`/`PrivateDevices`, read-only kernel interfaces, restricted address
  families, no new privileges.
- Standard paths moved to `/usr/bin/happ-ru-split` and
  `/usr/share/happ-ru-split/`.
- Release automation: tagged builds publish tarball, `.deb`, `.rpm`,
  `.pkg.tar.zst` and checksums; one-line installer downloads the latest release
  without requiring Go; standalone package build script.
- Tests/CI: network-namespace integration test, ShellCheck, golangci-lint.

## 0.2.0

- Modern desktop GUI (Gio): turquoise/violet gradient theme, glass cards,
  animated split switch, live Happ tunnel / uplink / prefix / service status.
- Simple toggle with polkit (`pkexec`) elevation; enable/disable persists via
  systemd. New CLI commands `gui` and `set-enabled on|off`.
- Installer now adds the application menu shortcut, icon and polkit policy.
- Offscreen snapshot test for the GUI; `make build` builds the GUI binary.

## 0.1.0

- `happ-ru-split` Go daemon for Linux: more-specific `proto 66` routes for RU
  IPv4 prefixes via the physical gateway, applied only while a Happ TUN
  interface is up and removed when it goes away.
- Event-driven reconciliation: cheap observers for TUN/uplink/CIDR changes plus
  a 30 s safety-net check; no per-second kernel churn. The whole list is applied
  in one `ip -batch` call (~0.3 s once per connect).
- CLI: `run`, `status [--json]`, `cleanup`, `update-cidrs`.
- `install.sh` + systemd units (`happ-ru-split.service`,
  `happ-ru-split-update.{service,timer}`), weekly CIDR list refresh.
- Cross-platform skeleton with a Windows base implementation
  (`internal/backend/windows`): batch `netsh` routes + adapter/uplink
  detection. Written and cross-compiled on Linux, NOT tested on Windows;
  WFP permits and a Windows service are still TODO.
