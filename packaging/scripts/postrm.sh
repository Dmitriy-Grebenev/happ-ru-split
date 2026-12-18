#!/bin/sh
set -e
systemctl daemon-reload >/dev/null 2>&1 || true
update-desktop-database -q >/dev/null 2>&1 || true
gtk-update-icon-cache -q -t /usr/share/icons/hicolor >/dev/null 2>&1 || true
exit 0
