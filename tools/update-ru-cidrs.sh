#!/usr/bin/env bash
# Refresh data/ru_cidrs.txt (IPv4) and data/ru_cidrs6.txt (IPv6) from the
# ipverse RIR aggregation.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT4="$DIR/data/ru_cidrs.txt"
OUT6="$DIR/data/ru_cidrs6.txt"
URL4="https://raw.githubusercontent.com/ipverse/rir-ip/master/country/ru/ipv4-aggregated.txt"
URL6="https://raw.githubusercontent.com/ipverse/rir-ip/master/country/ru/ipv6-aggregated.txt"

fetch() {
    local url="$1" out="$2" regex="$3" min="$4"
    local tmp
    tmp="$(mktemp)"
    trap 'rm -f "$tmp"' RETURN

    curl -fsSL "$url" \
        | grep -vE '^[[:space:]]*#|^[[:space:]]*$' \
        | grep -E '^[0-9a-fA-F]' > "$tmp"

    local count
    count="$(wc -l < "$tmp")"
    if [ "$count" -lt "$min" ]; then
        echo "Suspiciously few CIDRs in $url: $count" >&2
        exit 1
    fi
    if grep -vqE "$regex" "$tmp"; then
        echo "CIDR format check failed for $url" >&2
        exit 1
    fi
    mv "$tmp" "$out"
    echo "Updated $out: $count CIDRs"
}

fetch "$URL4" "$OUT4" '^[0-9]{1,3}(\.[0-9]{1,3}){3}/[0-9]{1,2}$' 1000
fetch "$URL6" "$OUT6" '^[0-9a-fA-F:]+/[0-9]{1,3}$' 500
