#!/bin/sh
set -e
systemctl disable --now happ-ru-split-update.timer >/dev/null 2>&1 || true
systemctl disable --now happ-ru-split.service >/dev/null 2>&1 || true
exit 0
