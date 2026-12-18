# happ-ru-split

**Russian IPv4/IPv6 subnets bypass the [Happ](https://happ.info/) TUN tunnel — everything
else goes through the tunnel.** No more routing Russian sites through a foreign
proxy server, without thousands of routes loaded into Happ's Xray core.

[Русская версия](README.ru.md)

<p align="center">
  <img src="docs/screenshot.png" width="420" alt="Happ RU Split window">
</p>

## How it works

Happ's TUN mode (Xray) installs default routes through the `happ-xray` interface
(`0.0.0.0/1` + `128.0.0.0/1`, and their IPv6 counterparts), so every packet leaves
through the proxy. This daemon keeps that behaviour for everything **except**
destinations inside Russian ranges, by adding more-specific routes straight to the
physical gateway:

```
ip -4 route replace <ru-prefix> via <physical gateway> dev <physical iface> proto 66
ip -6 route replace <ru-prefix> via <physical gateway6> dev <physical iface> proto 66
```

1. The daemon waits for a Happ TUN interface (`happ-xray`, `happ-tun`, `happ-wg`)
   while a Happ core process is running. No TUN → no routes, the kernel stays untouched.
2. When the TUN appears, it feeds all Russian prefixes to `ip -batch` in one process
   (`proto 66`, ~0.35 s for ~8.7k IPv4 prefixes). Every prefix is more specific than
   Happ's `/1` routes, so the kernel picks the physical route during the very first
   lookup — including the correct source address.
3. IPv6 works the same way and is applied automatically **when a physical IPv6
   default route exists** (2,160 RU IPv6 prefixes in the bundled list). On an
   IPv4-only uplink only IPv4 is bypassed.
4. When the TUN disappears (Happ disconnected / core stopped), the routes are removed
   (`ip route flush proto 66` for both families).
5. Changes are picked up from cheap OS state (`/sys/class/net`, `/proc/net/route`,
   `/proc/net/ipv6_route`, list file mtimes). No periodic route churn.

It is **event-driven**: a 1-second observer only re-applies when the TUN or the
physical gateway really changed, plus a 30-second safety-net reconcile that checks
the routes are still there.

The tool is a raw IP split (like AmneziaWG's `AllowedIPs`), not a domain split:
`.ru` sites behind a foreign CDN go through the tunnel, foreign sites hosted in
Russia go direct. Happ's own routing profiles are not touched.

## GUI and simple toggle

Open **Happ RU Split** from the application menu (or run `happ-ru-split gui`).
The window is monochrome in Happ's style and shows live status (Happ tunnel,
physical uplink, IPv4/IPv6 prefix counts, service state, list date) with one
minimal switch:

- **on** — the background daemon is enabled and running; Russian IPv4/IPv6
  destinations go directly while everything else follows the Happ tunnel.
- **off** — the daemon is disabled and stopped, its routes are removed, and all
  traffic goes through Happ.

Features:

- **polkit** (`pkexec`) elevation — a normal user just confirms the system password
  prompt; no terminal needed. The choice persists across reboots.
- **RU / EN** interface language (auto-detected from the locale, switchable in the
  footer).
- **Update list** button with the last update date (runs `update-cidrs` via polkit).
- Desktop notifications when the split activates/deactivates (via `notify-send`).
- If Happ is not connected yet, the window shows "Waiting for Happ" and the split
  starts automatically as soon as the tunnel appears.

`sudo ./install.sh` adds the menu entry, its icon and the polkit policy, so there is
nothing else to configure.

## Status

| Platform | Status |
| --- | --- |
| Linux (iproute2, IPv4 + IPv6) | ✅ working, netns integration test |
| Windows (IPv4 routes; WFP not done yet) | ⚠️ base code, **never tested on Windows** (written on Linux) |
| macOS / Android | not planned yet |

## Windows (experimental, untested)

> **Warning:** the Windows implementation was written on Linux, cross-compiled
> with `GOOS=windows` and **has never been run on a real Windows machine**.
> There was no way to test it in a Windows container on Linux either (Windows
> containers need a Windows kernel). Consider it a starting point to finish and
> debug on Windows.

What is already in `internal/backend/windows` / `internal/sys/windows.go`:

- detection of Happ's TUN adapter by name (`happ-*` / contains `happ` + `tun`,
  `xray`, `wg`; override with `HAPP_RU_SPLIT_IFACE=<adapter name>`);
- physical default route from `route.exe print -4`;
- batch of more-specific IPv4 routes for RU prefixes via the physical gateway,
  generated as a `netsh -f` script (`interface ipv4 add route prefix=...`);
- the applied list is stored in `%ProgramData%\happ-ru-split\applied_routes.txt`
  and used by `cleanup` / `status`.

Known gaps to finish on Windows: WFP permits for Happ's leak protection,
`netsh` syntax verification on real Windows, a Windows service/installer,
IPv6 routes, process check for Happ core, and tests. See `packaging/` only for
Linux at the moment.

## Requirements

- Linux with **systemd** and `ip` from iproute2 (no nftables needed);
- [Happ](https://github.com/Happ-proxy/happ-desktop) desktop version, **TUN mode**
  connected;
- root for the systemd unit (hardened: only `CAP_NET_ADMIN`, read-only system,
  private tmp/devices, restrictive address families);
- for the GUI: a desktop session (X11 or Wayland) with the usual EGL/Wayland/X11
  libraries; optional `libnotify` for notifications;
- for building from source: Go 1.24+ and the dev packages listed under [Building](#building).

## Install

### One-line installer (downloads the latest release)

```sh
curl -fsSL https://raw.githubusercontent.com/Dmitriy-Grebenev/happ-ru-split/main/install.sh | sudo bash
```

This downloads the `happ-ru-split-linux-<arch>.tar.gz` release asset and installs
everything — no Go compiler required.

### From a git clone (builds from source if needed)

```sh
git clone https://github.com/Dmitriy-Grebenev/happ-ru-split.git
cd happ-ru-split
make build
sudo ./install.sh
```

### Packages (GitHub Releases)

Every tagged release publishes:

- `happ-ru-split_<ver>_amd64.deb`, `happ-ru-split_<ver>_arm64.deb` (Debian/Ubuntu)
- `happ-ru-split-<ver>-1.x86_64.rpm`, `happ-ru-split-<ver>-1.aarch64.rpm` (Fedora/RHEL/openSUSE)
- `happ-ru-split-<ver>-1-x86_64.pkg.tar.zst`, `happ-ru-split-<ver>-1-aarch64.pkg.tar.zst` (Arch/Manjaro)
- `happ-ru-split-linux-amd64.tar.gz`, `happ-ru-split-linux-arm64.tar.gz` (portable archives; the one-line installer picks the architecture automatically)
- `SHA256SUMS`

Both `amd64` and `arm64` binaries/packages are built natively on matching GitHub runners.

`install.sh` installs:

- `/usr/bin/happ-ru-split` (CLI, daemon and GUI in one binary)
- `/usr/share/happ-ru-split/ru_cidrs.txt` and `ru_cidrs6.txt`
- `/etc/systemd/system/happ-ru-split.service` (enabled, hardened)
- `/etc/systemd/system/happ-ru-split-update.{service,timer}` (weekly list refresh)
- `/etc/happ-ru-split.conf` (optional config, created if missing)
- `/usr/share/applications/happ-ru-split.desktop` + icon (**Happ RU Split** in the menu)
- `/usr/share/polkit-1/actions/ru.happ.happ-ru-split.policy`

Then launch **Happ RU Split** from the app menu (or `happ-ru-split gui`), flip the
switch and connect in Happ as usual. An older `/usr/local` installation is migrated
automatically.

### Verify

```sh
happ-ru-split status
# Daemon running : yes
# Happ TUN       : happ-xray
# Split rules    : yes
# Uplink         : via 192.168.2.1 dev wlp2s0
# RU prefixes    : 8706

sudo happ-ru-split doctor   # full diagnostics

ip route get 5.255.255.242      # ya.ru -> via <physical gateway> dev <phys>, not happ-xray
ip route get 1.1.1.1            #       -> dev happ-xray (through the tunnel)
ip -6 route get 2a00:1450::1    # IPv6 RU -> via <physical IPv6 gateway> (if IPv6 uplink exists)
ip route show proto 66 | wc -l  # 8706 (+ IPv6 routes when available)
```

`happ-ru-split status --json` is available for scripts; it exits `0` when the
routes are active and `3` otherwise.

## Commands

```
happ-ru-split run [--list PATH] [--list6 PATH] [--state PATH] [--debug] [--poll 30s]
happ-ru-split status [--json]
happ-ru-split cleanup                     # remove all proto-66 routes
happ-ru-split update-cidrs [--list PATH] [--list6 PATH]  # refresh from ipverse/rir-ip
happ-ru-split gui                         # open the graphical window
happ-ru-split set-enabled on|off          # enable/disable the daemon (root)
happ-ru-split doctor                      # inspect Happ, TUN, uplink, lists, service
happ-ru-split version
```

## Configuration

The systemd unit reads `/etc/happ-ru-split.conf` (optional `KEY=VALUE` lines):

```
# HAPP_RU_SPLIT_IFACE=happ-xray      # custom Happ TUN interface name/prefix
# HAPP_RU_SPLIT_LIST=/usr/share/happ-ru-split/ru_cidrs.txt
# HAPP_RU_SPLIT_LIST6=/usr/share/happ-ru-split/ru_cidrs6.txt
# HAPP_RU_SPLIT_DEBUG=1             # verbose logging
```

The same environment variables are honored by the CLI and GUI.

## Update the subnet list

```sh
sudo happ-ru-split update-cidrs           # installed binary, updates IPv4 + IPv6
make update-cidrs                         # refresh data/ru_cidrs{,6}.txt in the repo
```

The GUI button and the weekly `happ-ru-split-update.timer` do the same
automatically. The daemon notices the changed files and reloads the routes.

## Uninstall

```sh
sudo ./install.sh --uninstall
```

or remove the package with your package manager. The daemon removes its routes on
stop (`SIGTERM`); after an unclean kill or reboot, the next start reconciles them.

## Files

```
/usr/bin/happ-ru-split
/usr/share/happ-ru-split/ru_cidrs.txt
/usr/share/happ-ru-split/ru_cidrs6.txt
/etc/happ-ru-split.conf
/etc/systemd/system/happ-ru-split.service
/etc/systemd/system/happ-ru-split-update.service
/etc/systemd/system/happ-ru-split-update.timer
/run/happ-ru-split/state.json
```

## Limitations

- **IPv6** bypass is applied only when a physical IPv6 default route with a gateway
  exists; on-link IPv6 default routes without a gateway are not handled yet. On
  Windows IPv6 is not implemented yet.
- Happ **TUN mode** only; in Proxy mode only proxy-aware apps use Happ and there is
  nothing to split at the kernel level.
- A future Happ version that renames its TUN interface (anything other than
  `happ-xray*`, `happ-tun*`, `happ-wg*`), its core process, or its install path
  (currently `/opt/happ/…`) needs a small update — or set `HAPP_RU_SPLIT_IFACE`.
- Routes live in the main table with protocol `66`; if a network manager flushes all
  routes on reconnect, the engine re-applies them on the next observer tick.
- Applying adds ~8.7k IPv4 routes (and ~2.1k IPv6 routes) in one `ip -batch` call,
  once per Happ connect; kernel lookup stays O(prefix bits).

## Repository layout

```
cmd/happ-ru-split/          CLI: run, status, cleanup, update-cidrs, gui, doctor
internal/cidrs/             CIDR parsing, validation, merging (IPv4 + IPv6)
internal/control/           status, enable/disable, list update, doctor
internal/gui/               Gio GUI: monochrome theme, RU/EN, snapshot test
internal/engine/            state machine: when to apply/cleanup
internal/daemon/            event loop, observers, signals
internal/state/             /run state.json
internal/sys/               OS helpers (Happ TUN detection, uplinks)
internal/backend/linux/     more-specific routes proto 66 (IPv4 + IPv6)
internal/backend/windows/   IPv4 routes via netsh (untested base); WFP planned
packaging/systemd/          hardened units and timer
packaging/                  desktop file, icon, polkit policy, nfpm, scripts
data/ru_cidrs.txt           bundled RU IPv4 list
data/ru_cidrs6.txt          bundled RU IPv6 list
tools/update-ru-cidrs.sh    refresh both bundled lists
tools/build-packages.sh     build tarball, .deb, .rpm, .pkg.tar.zst
tests/netns.sh              network-namespace integration test
```

## Building and testing

The GUI is built with [Gio](https://gioui.org) (pure Go; cgo is only used for the
X11/Wayland/EGL bindings). `novulkan` disables the optional Vulkan backend so the
Vulkan headers are not needed.

Build dependencies on Debian/Ubuntu:

```sh
sudo apt install gcc pkg-config libegl1-mesa-dev libwayland-dev \
  libxkbcommon-dev libxkbcommon-x11-dev libx11-dev libx11-xcb-dev \
  libxcursor-dev libxfixes-dev
```

On Arch/Manjaro the equivalent packages are `base-devel pkgconf libegl wayland
libxkbcommon libx11 libxcursor libxfixes`.

```sh
make build                 # Linux binary with GUI -> bin/happ-ru-split
make test                  # go test -tags novulkan ./...
golangci-lint run --build-tags novulkan ./...
shellcheck install.sh tools/*.sh tests/*.sh packaging/scripts/*.sh
sudo ./tests/netns.sh bin/happ-ru-split   # isolated IPv4/IPv6 routing test

# packages (needs nfpm and zstd):
tools/build-packages.sh 0.3.0 amd64

GOOS=windows GOARCH=amd64 go build -tags novulkan -o bin/happ-ru-split.exe ./cmd/happ-ru-split
```

Render a visual snapshot of the window offscreen:

```sh
SNAPSHOT="$PWD/docs/screenshot.png" go test -tags novulkan ./internal/gui -run TestSnapshot
```

## Third-party

- UI font: **Manrope** by Mikhail Sharanda, licensed under the SIL Open Font
  License 1.1 — see [`internal/gui/fonts/OFL.txt`](internal/gui/fonts/OFL.txt).

## License

MIT — see [LICENSE](LICENSE).
