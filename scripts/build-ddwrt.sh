#!/usr/bin/env bash
# Build for the R7000P's ARMv7 CPU without relying on unavailable VFP features.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/dist/ddwrt"

mkdir -p "$OUT"

echo "▶ [1/3] 构建前端"
cd "$ROOT/frontend"
npm run build

echo "▶ [2/3] 嵌入前端资源"
rm -rf "$ROOT/backend/web/dist"
cp -R "$ROOT/frontend/dist" "$ROOT/backend/web/dist"

echo "▶ [3/3] 交叉编译 linux/arm（GOARM=5 兼容模式）"
cd "$ROOT/backend"
GOOS=linux GOARCH=arm GOARM=5 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$OUT/baton-panel" ./cmd/baton-panel

echo "✓ 完成：$OUT/baton-panel"
