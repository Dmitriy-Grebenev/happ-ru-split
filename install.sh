#!/usr/bin/env bash
# Install happ-ru-split: the Go daemon, the CIDR list, the systemd unit and
# the weekly update timer.
#
#   sudo ./install.sh              install / update and (re)start
#   sudo ./install.sh --uninstall  stop and remove everything
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN="/usr/local/bin/happ-ru-split"
LIBDIR="/usr/local/share/happ-ru-split"
LIST="$LIBDIR/ru_cidrs.txt"
UNIT_DIR="/etc/systemd/system"
SERVICE="happ-ru-split.service"
UPDATE_SERVICE="happ-ru-split-update.service"
UPDATE_TIMER="happ-ru-split-update.timer"
STATE_DIR="/run/happ-ru-split"
DESKTOP="/usr/share/applications/happ-ru-split.desktop"
ICON="/usr/share/icons/hicolor/scalable/apps/happ-ru-split.svg"
POLICY="/usr/share/polkit-1/actions/ru.happ.happ-ru-split.policy"

if [ "$(id -u)" -ne 0 ]; then
    echo "Run as root: sudo $0 $*" >&2
    exit 1
fi

if [ "${1:-}" = "--uninstall" ]; then
    systemctl disable --now "$UPDATE_TIMER" 2>/dev/null || true
    systemctl disable --now "$SERVICE" 2>/dev/null || true
    rm -f "$UNIT_DIR/$SERVICE" "$UNIT_DIR/$UPDATE_SERVICE" "$UNIT_DIR/$UPDATE_TIMER"
    systemctl daemon-reload
    rm -f "$BIN" "$LIST" "$DESKTOP" "$ICON" "$POLICY"
    rmdir "$LIBDIR" 2>/dev/null || true
    rm -rf "$STATE_DIR"
    update-desktop-database -q 2>/dev/null || true
    gtk-update-icon-cache -q -t /usr/share/icons/hicolor 2>/dev/null || true
    echo "happ-ru-split uninstalled"
    exit 0
fi

if [ ! -x "$DIR/bin/happ-ru-split" ]; then
    if command -v go >/dev/null 2>&1; then
        (cd "$DIR" && make build)
    else
        echo "No binary at $DIR/bin/happ-ru-split and Go is not installed." >&2
        exit 1
    fi
fi

if [ ! -s "$DIR/data/ru_cidrs.txt" ]; then
    echo "Downloading CIDR list..."
    "$DIR/bin/happ-ru-split" update-cidrs --list "$DIR/data/ru_cidrs.txt"
fi

install -Dm0755 "$DIR/bin/happ-ru-split" "$BIN"
install -Dm0644 "$DIR/data/ru_cidrs.txt" "$LIST"

install -Dm0644 "$DIR/packaging/systemd/$SERVICE" "$UNIT_DIR/$SERVICE"
install -Dm0644 "$DIR/packaging/systemd/$UPDATE_SERVICE" "$UNIT_DIR/$UPDATE_SERVICE"
install -Dm0644 "$DIR/packaging/systemd/$UPDATE_TIMER" "$UNIT_DIR/$UPDATE_TIMER"

# Desktop shortcut, icon and polkit policy for the GUI toggle.
install -Dm0644 "$DIR/packaging/happ-ru-split.desktop" "$DESKTOP"
install -Dm0644 "$DIR/packaging/happ-ru-split.svg" "$ICON"
install -Dm0644 "$DIR/packaging/ru.happ.happ-ru-split.policy" "$POLICY"
update-desktop-database -q 2>/dev/null || true
gtk-update-icon-cache -q -t /usr/share/icons/hicolor 2>/dev/null || true

systemctl daemon-reload
# The daemon removes its own rules on SIGTERM; then the new unit starts fresh.
systemctl enable "$SERVICE" >/dev/null 2>&1 || true
systemctl restart "$SERVICE"
systemctl enable --now "$UPDATE_TIMER" >/dev/null 2>&1 || true

echo
echo "happ-ru-split installed."
echo
echo "  App menu:  Happ RU Split  (or run: happ-ru-split gui)"
echo "  Status:    happ-ru-split status"
echo "  Logs:      journalctl -u happ-ru-split -f"
echo
echo "Open Happ and connect (TUN mode). Russian IPv4 sites will then go"
echo "direct; everything else goes through the Happ tunnel. The big switch"
echo "in the GUI turns the split on and off (asks for administrator rights)."
