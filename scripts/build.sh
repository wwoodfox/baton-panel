#!/usr/bin/env bash
# baton-panel 一键构建：前端 build → 拷贝到 backend/web/dist → go build
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "▶ [1/3] 构建前端"
cd frontend
npm run build

echo "▶ [2/3] 拷贝前端产物到 backend/web/dist"
cd "$ROOT"
rm -rf backend/web/dist
cp -r frontend/dist backend/web/dist

echo "▶ [3/3] 构建后端（交叉编译 ARM64）"
cd backend
# 默认交叉编译 linux/arm64（本腾 U4 目标）；本地调试用 GOOS= GOARCH= 清空
GOOS="${GOOS:-linux}"
GOARCH="${GOARCH:-arm64}"
GOOS="$GOOS" GOARCH="$GOARCH" CGO_ENABLED=0 go build -o "$ROOT/baton-panel" ./cmd/baton-panel

echo "✓ 完成：$ROOT/baton-panel (GOOS=$GOOS GOARCH=$GOARCH)"
