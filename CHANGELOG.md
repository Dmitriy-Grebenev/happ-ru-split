# Changelog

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
