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
- Cross-platform skeleton with a Windows backend stub
  (`internal/backend/windows`) that builds with `GOOS=windows`.
