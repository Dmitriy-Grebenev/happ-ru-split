#!/usr/bin/env bash
# Integration test for the Linux backend in an isolated network namespace.
#
# Simulates Happ TUN routes (0.0.0.0/1 + 128.0.0.0/1 via "happ-xray", and the
# IPv6 equivalents) on top of a physical default route, runs the daemon and
# verifies that:
#   - Russian IPv4/IPv6 prefixes are routed via the physical gateway/uplink;
#   - other destinations still go via the Happ TUN;
#   - changing the physical gateway updates the routes;
#   - stopping the daemon removes all proto-66 routes.
#
# Needs root (network namespaces). Run: sudo ./tests/netns.sh [binary]
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="${1:-$DIR/bin/happ-ru-split}"
if [ ! -x "$BIN" ]; then
    echo "Binary not found: $BIN (run make build first)" >&2
    exit 1
fi
if [ "$(id -u)" -ne 0 ]; then
    echo "Run as root: sudo $0" >&2
    exit 1
fi

NS="hrs-test-$$"
WORK="$(mktemp -d)"
DAEMON_PID=""
cleanup() {
    if [ -n "$DAEMON_PID" ]; then
        kill "$DAEMON_PID" 2>/dev/null || true
        wait "$DAEMON_PID" 2>/dev/null || true
    fi
    ip netns del "$NS" 2>/dev/null || true
    rm -rf "$WORK"
}
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; echo "--- daemon log ---" >&2; cat "$WORK/daemon.log" >&2 || true; exit 1; }
pass() { echo "ok: $*"; }

# Fixture lists: small and deterministic.
cat > "$WORK/v4.txt" <<'EOF'
5.255.255.0/24
77.88.44.0/24
EOF
cat > "$WORK/v6.txt" <<'EOF'
2a00:1450::/32
EOF

ip netns add "$NS"
NSE() { ip netns exec "$NS" "$@"; }

# Physical uplink simulation (veth/dummy with a default route, metric 600).
NSE ip link set lo up
# TUN devices are used for the simulated links (the tun module is present on
# desktop systems; dummy/veth modules may not be installed).
NSE ip tuntap add dev uplink0 mode tun
NSE ip link set uplink0 up
NSE ip addr add 10.0.0.2/24 dev uplink0
NSE ip -6 addr add 2001:db8:1::2/64 dev uplink0 nodad
NSE ip route add default via 10.0.0.1 dev uplink0 metric 600
NSE ip -6 route add default via 2001:db8:1::1 dev uplink0 metric 600

# Simulated Happ TUN: more specific routes take over the default route.
NSE ip tuntap add dev happ-xray mode tun
NSE ip link set happ-xray up
NSE ip addr add 172.19.0.1/30 dev happ-xray
NSE ip -6 addr add fd00::1/64 dev happ-xray nodad
NSE ip route add 0.0.0.0/1 dev happ-xray
NSE ip route add 128.0.0.0/1 dev happ-xray
NSE ip -6 route add ::/1 dev happ-xray
NSE ip -6 route add 8000::/1 dev happ-xray

start_daemon() {
    : > "$WORK/daemon.log"
    # Direct command (not through the NSE function) so $! is the daemon
    # process itself and SIGTERM reaches its graceful cleanup handler.
    ip netns exec "$NS" env HAPP_RU_SPLIT_FORCE_TUN=happ-xray \
        "$BIN" run --list "$WORK/v4.txt" --list6 "$WORK/v6.txt" \
        --state "$WORK/state.json" --poll 2s --debug >> "$WORK/daemon.log" 2>&1 &
    DAEMON_PID=$!
}

wait_for() { # wait_for <description> <command...>
    local desc="$1"; shift
    for _ in $(seq 1 50); do
        if "$@" >/dev/null 2>&1; then return 0; fi
        sleep 0.2
    done
    fail "timeout waiting for: $desc"
}

routes_ready() {
    grep -q '5.255.255.0/24' <<< "$(NSE ip -4 route show proto 66)" &&
        grep -q '2a00:1450::/32' <<< "$(NSE ip -6 route show proto 66)"
}

start_daemon
wait_for "routes applied" routes_ready
pass "routes applied"

# Behaviour checks.
out="$(NSE ip -4 route get 5.255.255.242)"
grep -q 'via 10.0.0.1 dev uplink0' <<< "$out" || fail "RU IPv4 did not go via physical uplink: $out"
if grep -q 'happ-xray' <<< "$out"; then fail "RU IPv4 still uses happ-xray: $out"; fi
pass "RU IPv4 goes directly via uplink0"

out="$(NSE ip -4 route get 1.1.1.1)"
grep -q 'dev happ-xray' <<< "$out" || fail "non-RU IPv4 did not go via happ-xray: $out"
pass "non-RU IPv4 goes via happ-xray"

out="$(NSE ip -6 route get 2a00:1450::1)"
grep -q 'via 2001:db8:1::1 dev uplink0' <<< "$out" || fail "RU IPv6 did not go via physical uplink: $out"
pass "RU IPv6 goes directly via uplink0"

out="$(NSE ip -6 route get 2606:4700::1)"
grep -q 'dev happ-xray' <<< "$out" || fail "non-RU IPv6 did not go via happ-xray: $out"
pass "non-RU IPv6 goes via happ-xray"

[ "$(NSE ip -4 route show proto 66 | wc -l)" -eq 2 ] || fail "expected 2 IPv4 proto-66 routes"
[ "$(NSE ip -6 route show proto 66 | wc -l)" -eq 1 ] || fail "expected 1 IPv6 proto-66 route"
pass "route counts match the fixture"

# Gateway change: daemon must re-apply via the new IPv4 gateway.
NSE ip addr add 10.1.0.2/24 dev uplink0
NSE ip route replace default via 10.1.0.1 dev uplink0 metric 600
gateway_changed() {
    grep -q 'via 10.1.0.1 dev uplink0' <<< "$(NSE ip -4 route show proto 66)"
}
wait_for "gateway change re-applied" gateway_changed
pass "gateway change re-applied"

# Stop: everything must be removed.
kill -TERM "$DAEMON_PID"
wait "$DAEMON_PID" 2>/dev/null || true
DAEMON_PID=""
[ -z "$(NSE ip -4 route show proto 66)" ] || fail "IPv4 proto-66 routes left after stop"
[ -z "$(NSE ip -6 route show proto 66)" ] || fail "IPv6 proto-66 routes left after stop"
pass "cleanup on stop"

echo "All netns integration checks passed."
