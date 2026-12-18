# happ-ru-split

**Russian IPv4 subnets bypass the [Happ](https://happ.info/) TUN tunnel — everything
else goes through the tunnel.** No more routing Russian sites through a foreign
proxy server, and without loading thousands of `ip route` entries into the kernel
(and into Happ's Xray core).

[Русская версия](README.ru.md)

## How it works

Happ's TUN mode (Xray) installs a default route through the `happ-xray` interface,
so every packet leaves through the proxy. This daemon keeps that behaviour for
everything **except** destinations inside Russian IPv4 ranges, by adding
more-specific routes for Russian prefixes straight to the physical gateway:

```
ip route replace <ru-prefix> via <physical gateway> dev <physical iface> proto 66
```

1. The daemon waits for a Happ TUN interface (`happ-xray`, `happ-tun`, `happ-wg`)
   while a Happ core process is running. No TUN → no routes, the kernel stays untouched.
2. When the TUN appears, it feeds all ~8.7k Russian prefixes to `ip -batch` in one
   process (`proto 66`, applied in ~0.3 s). Every Russian prefix is more specific
   than Happ's `0.0.0.0/1` + `128.0.0.0/1` routes, so the kernel picks the physical
   route during the very first lookup — including the correct source address.
   Everything else follows Happ's routes into the tunnel.
3. When the TUN disappears (Happ disconnected / core stopped), the routes are
   removed (`ip route flush proto 66`).
4. Changes are picked up from cheap OS state (`/sys/class/net`, `/proc/net/route`,
   the CIDR file mtime). There is no periodic route churn and no nftables needed.

It is **event-driven**: a 1-second observer only re-applies when the TUN or the
physical gateway really changed, plus a 30-second safety-net reconcile that
verifies the routes are still there.

The tool is a raw IP split (like AmneziaWG's `AllowedIPs`), not a domain split:
`.ru` sites behind a foreign CDN go through the tunnel, foreign sites hosted in
Russia go direct. Happy's own routing profiles still work, but adding thousands
of CIDRs to `directIp` is no longer needed.

## Status

| Platform | Status |
| --- | --- |
| Linux (iproute2, proto 66 routes) | ✅ working |
| Windows (WFP + routes) | 🚧 stub, see `internal/backend/windows` |
| macOS / Android | not planned yet |

The engine, CIDR list handling, CLI and daemon are cross-platform Go; the
Linux kernel backend lives in `internal/backend/linux`, the Windows backend will
plug into the same interfaces.

## Requirements

- Linux with **systemd** and `ip` from iproute2 (no nftables needed);
- [Happ](https://github.com/Happ-proxy/happ-desktop) desktop version, **TUN
  mode** connected (Happ's default; Proxy mode is left alone);
- root (the systemd unit runs as root).

## Install

```sh
git clone https://github.com/Dmitriy-Grebenev/happ-ru-split.git
cd happ-ru-split
make build          # or: go build -o bin/happ-ru-split ./cmd/happ-ru-split
sudo ./install.sh
```

`install.sh` installs:

- `/usr/local/bin/happ-ru-split`
- `/usr/local/share/happ-ru-split/ru_cidrs.txt`
- `/etc/systemd/system/happ-ru-split.service` (starts at boot, enabled)
- `/etc/systemd/system/happ-ru-split-update.{service,timer}` (weekly list refresh)

Then open Happ and connect as usual. Within a second of the tunnel coming up,
`happ-ru-split status` shows the split active. **No button to press in Happ**:
its routing profile and subscription are not touched.

### Verify

```sh
happ-ru-split status
# Daemon running : yes
# Happ TUN       : happ-xray
# Split rules    : yes
# Uplink         : via 192.168.2.1 dev wlp2s0
# RU prefixes    : 8706

ip route get 5.255.255.242      # ya.ru -> via <physical gateway> dev <phys>, not happ-xray
ip route get 1.1.1.1            #       -> dev happ-xray (through the tunnel)
ip route show proto 66 | wc -l  # 8706
```

`happ-ru-split status --json` is available for scripts; it exits `0` when the
rules are active and `3` otherwise.

## Commands

```
happ-ru-split run [--list PATH] [--state PATH] [--debug] [--poll 30s]
happ-ru-split status [--json]
happ-ru-split cleanup                     # remove all proto-66 routes
happ-ru-split update-cidrs [--list PATH]  # refresh list from ipverse/rir-ip
happ-ru-split version
```

`sudo systemctl restart happ-ru-split` after `update-cidrs` is not needed: the
daemon notices the changed list and re-applies the routes.

## Update the subnet list

```sh
sudo happ-ru-split update-cidrs            # installed binary
# or:
make update-cidrs && sudo ./install.sh     # refresh data/ru_cidrs.txt in the repo
```

The weekly `happ-ru-split-update.timer` does the same automatically.

## Uninstall

```sh
sudo ./install.sh --uninstall
```

The daemon removes its routes on stop (`SIGTERM`). After an unclean kill or a
reboot, `happ-ru-split run` reconciles the state on the next start, and
`happ-ru-split cleanup` removes everything manually.

## Files

```
/usr/local/bin/happ-ru-split
/usr/local/share/happ-ru-split/ru_cidrs.txt
/etc/systemd/system/happ-ru-split.service
/etc/systemd/system/happ-ru-split-update.service
/etc/systemd/system/happ-ru-split-update.timer
/run/happ-ru-split/state.json
```

## Limitations

- **IPv4 only** for now (the list is IPv4).
- Happ **TUN mode** only; in Proxy mode only proxy-aware apps use Happ and there
  is nothing to split at the kernel level.
- A future Happ version that renames its TUN interface (anything other than
  `happ-xray*`, `happ-tun*`, `happ-wg*`), its core process, or its install path
  (currently `/opt/happ/…`) needs a small update in `internal/sys/sys.go`. The
  daemon does not touch Happ's files.
- Routes live in the main table with protocol `66`; a network manager that
  flushes all routes on reconnect also drops them, and the engine re-applies
  them on its next observer tick (or 30-second safety net).
- Applying the split adds ~8.7k routes in one `ip -batch` call (about 0.3 s
  once per Happ connect), not per packet: kernel lookup stays O(prefix bits).

## Repository layout

```
cmd/happ-ru-split/          CLI: run, status, cleanup, update-cidrs
internal/cidrs/             CIDR parsing, validation, merging
internal/engine/            state machine: when to apply/cleanup
internal/daemon/            event loop, observers, signals
internal/state/             /run state.json
internal/sys/               OS helpers (Happ TUN detection, uplink)
internal/backend/linux/     more-specific routes proto 66 (Linux)
internal/backend/windows/   WFP + routes (stub, next milestone)
packaging/systemd/          units and timer
data/ru_cidrs.txt           bundled RU IPv4 list
tools/update-ru-cidrs.sh    refresh the bundled list
```

## Building

```sh
go vet ./... && go test ./...
go build -o bin/happ-ru-split ./cmd/happ-ru-split          # Linux
GOOS=windows go build ./cmd/happ-ru-split                  # Windows (CLI; backend stub)
```

## License

MIT — see [LICENSE](LICENSE).
