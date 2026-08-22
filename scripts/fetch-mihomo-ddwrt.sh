#!/usr/bin/env bash
# Download the official Linux ARMv5 compatibility build. The R7000P CPU is
# ARMv7, but its DD-WRT userspace does not expose VFP support.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/dist/ddwrt"
VERSION="${MIHOMO_VERSION:-v1.19.29}"
ASSET="mihomo-linux-armv5-${VERSION}.gz"
URL="https://github.com/MetaCubeX/mihomo/releases/download/${VERSION}/${ASSET}"

mkdir -p "$OUT"
curl -fL --retry 3 --output "$OUT/mihomo.gz" "$URL"
gzip -dc "$OUT/mihomo.gz" > "$OUT/mihomo"
chmod 0755 "$OUT/mihomo"
rm -f "$OUT/mihomo.gz"
file "$OUT/mihomo"
