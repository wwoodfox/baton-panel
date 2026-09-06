#!/usr/bin/env bash
# Download the official static Linux ARM64 build for Armbian hosts.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/dist/armbian"
VERSION="${MIHOMO_VERSION:-v1.19.29}"
ASSET="mihomo-linux-arm64-${VERSION}.gz"
URL="https://github.com/MetaCubeX/mihomo/releases/download/${VERSION}/${ASSET}"

mkdir -p "$OUT"
curl -fL --retry 3 --output "$OUT/mihomo.gz" "$URL"
gzip -dc "$OUT/mihomo.gz" > "$OUT/mihomo"
chmod 0755 "$OUT/mihomo"
rm -f "$OUT/mihomo.gz"
file "$OUT/mihomo"
