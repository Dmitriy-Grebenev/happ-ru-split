#!/usr/bin/env bash
# Install happ-ru-split: binary (CLI + daemon + GUI), CIDR lists, systemd units,
# desktop shortcut, icon, polkit policy and the weekly update timer.
#
# From a repo clone or extracted release archive:
#   sudo ./install.sh
# From the internet (downloads the latest release tarball automatically):
#   curl -fsSL https://raw.githubusercontent.com/Dmitriy-Grebenev/happ-ru-split/main/install.sh | sudo bash
#
#   sudo ./install.sh --uninstall
set -euo pipefail

REPO_URL="https://github.com/Dmitriy-Grebenev/happ-ru-split"

BIN="/usr/bin/happ-ru-split"
LIBDIR="/usr/share/happ-ru-split"
LIST="$LIBDIR/ru_cidrs.txt"
LIST6="$LIBDIR/ru_cidrs6.txt"
UNIT_DIR="/etc/systemd/system"
SERVICE="happ-ru-split.service"
UPDATE_SERVICE="happ-ru-split-update.service"
UPDATE_TIMER="happ-ru-split-update.timer"
STATE_DIR="/run/happ-ru-split"
DESKTOP="/usr/share/applications/happ-ru-split.desktop"
ICON="/usr/share/icons/hicolor/scalable/apps/happ-ru-split.svg"
POLICY="/usr/share/polkit-1/actions/ru.happ.happ-ru-split.policy"
CONF="/etc/happ-ru-split.conf"

TMPDIR=""
cleanup_tmp() { [ -n "$TMPDIR" ] && rm -rf "$TMPDIR"; }
trap cleanup_tmp EXIT

PIPED=0
if [ -z "${BASH_SOURCE[0]:-}" ]; then
    PIPED=1
fi

detect_dir() {
    if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "$(dirname "${BASH_SOURCE[0]}")/install.sh" ]; then
        (cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
    else
        pwd -P
    fi
}

arch_name() {
    case "$(uname -m)" in
        x86_64|amd64) echo "amd64" ;;
        aarch64|arm64) echo "arm64" ;;
        *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
    esac
}

fetch_release() {
    command -v curl >/dev/null 2>&1 || { echo "curl is required to download the release" >&2; exit 1; }
    command -v tar >/dev/null 2>&1 || { echo "tar is required to unpack the release" >&2; exit 1; }
    local arch url
    arch="$(arch_name)"
    url="$REPO_URL/releases/latest/download/happ-ru-split-linux-$arch.tar.gz"
    echo "Downloading $url ..." >&2
    TMPDIR="$(mktemp -d)"
    curl -fsSL "$url" | tar -xz -C "$TMPDIR"
    if [ ! -x "$TMPDIR/happ-ru-split/bin/happ-ru-split" ]; then
        echo "Unexpected release archive layout" >&2
        exit 1
    fi
    DIR="$TMPDIR/happ-ru-split"
}

DIR="$(detect_dir)"

if [ "$(id -u)" -ne 0 ]; then
    if [ "${1:-}" = "--uninstall" ]; then
        echo "Run as root: sudo $0 --uninstall" >&2
    elif [ -t 0 ]; then
        echo "Run as root: sudo $0" >&2
    else
        echo "Run with sudo, e.g.: curl -fsSL https://raw.githubusercontent.com/Dmitriy-Grebenev/happ-ru-split/main/install.sh | sudo bash" >&2
    fi
    exit 1
fi

if [ "${1:-}" = "--uninstall" ]; then
    systemctl disable --now "$UPDATE_TIMER" 2>/dev/null || true
    systemctl disable --now "$SERVICE" 2>/dev/null || true
    rm -f "$UNIT_DIR/$SERVICE" "$UNIT_DIR/$UPDATE_SERVICE" "$UNIT_DIR/$UPDATE_TIMER"
    systemctl daemon-reload
    rm -f "$BIN" "$LIST" "$LIST6" "$DESKTOP" "$ICON" "$POLICY"
    rm -f /usr/local/bin/happ-ru-split
    rm -rf "$LIBDIR" /usr/local/share/happ-ru-split "$STATE_DIR"
    update-desktop-database -q 2>/dev/null || true
    gtk-update-icon-cache -q -t /usr/share/icons/hicolor 2>/dev/null || true
    echo "happ-ru-split uninstalled"
    exit 0
fi

# Standalone (piped or copied without the repo files): always use the release,
# even if the current directory happens to look like a checkout.
if [ "$PIPED" -eq 1 ] || [ ! -f "$DIR/packaging/happ-ru-split.desktop" ] || [ ! -f "$DIR/data/ru_cidrs.txt" ]; then
    fetch_release
fi

# Need a binary. Build from source if Go is available, otherwise use the release.
if [ ! -x "$DIR/bin/happ-ru-split" ]; then
    if command -v go >/dev/null 2>&1 && [ -f "$DIR/go.mod" ]; then
        (cd "$DIR" && make build)
    else
        fetch_release
    fi
fi

# Need both CIDR lists; fetch them if missing.
if [ ! -s "$DIR/data/ru_cidrs.txt" ] || [ ! -s "$DIR/data/ru_cidrs6.txt" ]; then
    mkdir -p "$DIR/data"
    "$DIR/bin/happ-ru-split" update-cidrs \
        --list "$DIR/data/ru_cidrs.txt" --list6 "$DIR/data/ru_cidrs6.txt"
fi

# Remove an older /usr/local installation if present.
if [ -e /usr/local/bin/happ-ru-split ]; then
    systemctl disable --now "$SERVICE" 2>/dev/null || true
    rm -f /usr/local/bin/happ-ru-split
    rm -rf /usr/local/share/happ-ru-split
fi

install -Dm0755 "$DIR/bin/happ-ru-split" "$BIN"
install -Dm0644 "$DIR/data/ru_cidrs.txt" "$LIST"
install -Dm0644 "$DIR/data/ru_cidrs6.txt" "$LIST6"

install -Dm0644 "$DIR/packaging/systemd/$SERVICE" "$UNIT_DIR/$SERVICE"
install -Dm0644 "$DIR/packaging/systemd/$UPDATE_SERVICE" "$UNIT_DIR/$UPDATE_SERVICE"
install -Dm0644 "$DIR/packaging/systemd/$UPDATE_TIMER" "$UNIT_DIR/$UPDATE_TIMER"

# Desktop shortcut, icon and polkit policy for the GUI toggle.
install -Dm0644 "$DIR/packaging/happ-ru-split.desktop" "$DESKTOP"
install -Dm0644 "$DIR/packaging/happ-ru-split.svg" "$ICON"
install -Dm0644 "$DIR/packaging/ru.happ.happ-ru-split.policy" "$POLICY"
update-desktop-database -q 2>/dev/null || true
gtk-update-icon-cache -q -t /usr/share/icons/hicolor 2>/dev/null || true

# Default configuration file (environment variables used by the systemd unit).
if [ ! -f "$CONF" ]; then
    cat > "$CONF" <<'EOF'
# happ-ru-split configuration (read by happ-ru-split.service via EnvironmentFile).
# Uncomment and edit if your setup differs from the defaults:
#
# HAPP_RU_SPLIT_IFACE=happ-xray
# HAPP_RU_SPLIT_LIST=/usr/share/happ-ru-split/ru_cidrs.txt
# HAPP_RU_SPLIT_LIST6=/usr/share/happ-ru-split/ru_cidrs6.txt
# HAPP_RU_SPLIT_DEBUG=1
EOF
    chmod 0644 "$CONF"
fi

systemctl daemon-reload
systemctl enable "$SERVICE" >/dev/null 2>&1 || true
systemctl restart "$SERVICE"
systemctl enable --now "$UPDATE_TIMER" >/dev/null 2>&1 || true

echo
echo "happ-ru-split installed."
echo
echo "  App menu:  Happ RU Split  (or run: happ-ru-split gui)"
echo "  Status:    happ-ru-split status"
echo "  Diagnose:  sudo happ-ru-split doctor"
echo "  Logs:      journalctl -u happ-ru-split -f"
echo
echo "Open Happ and connect (TUN mode). Russian IPv4/IPv6 destinations will"
echo "then go direct; everything else goes through the Happ tunnel. The switch"
echo "in the GUI turns the split on and off (asks for administrator rights)."
