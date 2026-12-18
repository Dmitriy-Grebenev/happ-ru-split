# Changelog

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
