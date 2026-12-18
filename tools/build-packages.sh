#!/usr/bin/env bash
# Build release artifacts: Linux tarball, .deb, .rpm and Arch .pkg.tar.zst.
#
# Usage: tools/build-packages.sh [VERSION] [ARCH]
#   VERSION defaults to git describe, ARCH to amd64 (or arm64).
# Requires bin/happ-ru-split (run `make build` first), nfpm, tar and zstd.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR"

VERSION="${1:-$(git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo 0.0.0)}"
ARCH="${2:-amd64}"

case "$ARCH" in
    amd64) DEB_ARCH=amd64; RPM_ARCH=x86_64; ARCH_PKG=x86_64 ;;
    arm64) DEB_ARCH=arm64; RPM_ARCH=aarch64; ARCH_PKG=aarch64 ;;
    *) echo "Unsupported ARCH: $ARCH" >&2; exit 1 ;;
esac

if [ ! -x bin/happ-ru-split ]; then
    echo "bin/happ-ru-split is missing; run 'make build' first" >&2
    exit 1
fi
if ! command -v nfpm >/dev/null 2>&1; then
    echo "nfpm is required (go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest)" >&2
    exit 1
fi

DIST="$DIR/dist"
rm -rf "$DIST"
mkdir -p "$DIST"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

# --- Linux tarball (used by the one-line installer) ---
STAGE="$WORK/tarball/happ-ru-split"
mkdir -p "$STAGE/bin" "$STAGE/data"
cp bin/happ-ru-split "$STAGE/bin/"
cp data/ru_cidrs.txt data/ru_cidrs6.txt "$STAGE/data/"
cp -R packaging "$STAGE/"
cp install.sh LICENSE README.md README.ru.md CHANGELOG.md "$STAGE/"
tar -czf "$DIST/happ-ru-split-linux-$ARCH.tar.gz" -C "$WORK/tarball" happ-ru-split

# --- deb + rpm via nfpm ---
CFG="$WORK/nfpm.yaml"
sed -e "s/__ARCH__/$DEB_ARCH/g" -e "s/__VERSION__/$VERSION/g" packaging/nfpm.yaml > "$CFG"
# nfpm's arch field is shared by deb/rpm; for arm64 it expects arm64/aarch64
# depending on the packager, so patch per format when needed.
nfpm package --config "$CFG" --packager deb --target "$DIST/happ-ru-split_${VERSION}_${DEB_ARCH}.deb"
RPM_CFG="$WORK/nfpm-rpm.yaml"
sed -e "s/^arch: .*/arch: $RPM_ARCH/" "$CFG" > "$RPM_CFG"
nfpm package --config "$RPM_CFG" --packager rpm --target "$DIST/happ-ru-split-${VERSION}-1.${RPM_ARCH}.rpm"

# --- Arch Linux .pkg.tar.zst ---
if ! command -v zstd >/dev/null 2>&1; then
    echo "zstd is required for the Arch package" >&2
    exit 1
fi
APKG="$WORK/arch"
mkdir -p "$APKG/usr/bin" "$APKG/usr/share/happ-ru-split" \
    "$APKG/usr/lib/systemd/system" "$APKG/usr/share/applications" \
    "$APKG/usr/share/icons/hicolor/scalable/apps" "$APKG/usr/share/polkit-1/actions"
install -m0755 bin/happ-ru-split "$APKG/usr/bin/happ-ru-split"
install -m0644 data/ru_cidrs.txt data/ru_cidrs6.txt "$APKG/usr/share/happ-ru-split/"
install -m0644 packaging/systemd/happ-ru-split.service "$APKG/usr/lib/systemd/system/"
install -m0644 packaging/systemd/happ-ru-split-update.service "$APKG/usr/lib/systemd/system/"
install -m0644 packaging/systemd/happ-ru-split-update.timer "$APKG/usr/lib/systemd/system/"
install -m0644 packaging/happ-ru-split.desktop "$APKG/usr/share/applications/"
install -m0644 packaging/happ-ru-split.svg "$APKG/usr/share/icons/hicolor/scalable/apps/"
install -m0644 packaging/ru.happ.happ-ru-split.policy "$APKG/usr/share/polkit-1/actions/"
install -m0644 packaging/happ-ru-split.conf.example "$APKG/usr/share/happ-ru-split/"

SIZE="$(du -sb "$APKG/usr" | awk '{print $1}')"
cat > "$APKG/.PKGINFO" <<EOF
pkgname = happ-ru-split
pkgver = ${VERSION}-1
pkgdesc = Russian IPv4/IPv6 subnets bypass the Happ TUN tunnel
url = https://github.com/Dmitriy-Grebenev/happ-ru-split
builddate = $(date +%s)
packager = Dmitriy Grebenev <d-grebenev@mail.ru>
size = ${SIZE}
arch = ${ARCH_PKG}
license = MIT
depend = iproute2
optdepend = libnotify: desktop notifications
optdepend = happ: Happ VPN client (TUN mode)
provides = happ-ru-split
EOF

cat > "$APKG/.INSTALL" <<'EOF'
post_install() {
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl enable happ-ru-split.service >/dev/null 2>&1 || true
  systemctl restart happ-ru-split.service >/dev/null 2>&1 || true
  systemctl enable --now happ-ru-split-update.timer >/dev/null 2>&1 || true
  update-desktop-database -q >/dev/null 2>&1 || true
  gtk-update-icon-cache -q -t /usr/share/icons/hicolor >/dev/null 2>&1 || true
}
post_upgrade() {
  post_install
}
pre_remove() {
  systemctl disable --now happ-ru-split-update.timer >/dev/null 2>&1 || true
  systemctl disable --now happ-ru-split.service >/dev/null 2>&1 || true
}
post_remove() {
  systemctl daemon-reload >/dev/null 2>&1 || true
  update-desktop-database -q >/dev/null 2>&1 || true
  gtk-update-icon-cache -q -t /usr/share/icons/hicolor >/dev/null 2>&1 || true
}
EOF

tar --zstd -cf "$DIST/happ-ru-split-${VERSION}-1-${ARCH_PKG}.pkg.tar.zst" -C "$APKG" .PKGINFO .INSTALL usr

# --- checksums ---
(cd "$DIST" && sha256sum ./* > SHA256SUMS)

echo "Artifacts in $DIST:"
ls -lh "$DIST"
