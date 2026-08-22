#!/usr/bin/env bash
# Deploy to a DD-WRT router with a persistent /opt or /jffs data volume.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGET="${1:-my-ddwrt}"
BASE="${BATON_DDWRT_HOME:-/opt/baton-panel}"
BUILD="$ROOT/dist/ddwrt"
STAGE="/tmp/baton-panel-ddwrt-deploy"

for file in "$BUILD/baton-panel" "$BUILD/mihomo"; do
  if [[ ! -f "$file" ]]; then
    echo "缺少 $file；先执行 scripts/build-ddwrt.sh 和 scripts/fetch-mihomo-ddwrt.sh" >&2
    exit 1
  fi
done

echo "▶ 检查 DD-WRT 持久化目录"
ssh "$TARGET" "test -d '$BASE' && test -w '$BASE'"

echo "▶ 上传部署文件"
ssh "$TARGET" "rm -rf '$STAGE' && mkdir -p '$STAGE'"
scp \
  "$BUILD/baton-panel" \
  "$BUILD/mihomo" \
  "$ROOT/backend/config.ddwrt.yaml.example" \
  "$ROOT/scripts/ddwrt/baton-panel-control" \
  "$ROOT/scripts/ddwrt/ddwrt-startup" \
  "$ROOT/scripts/ddwrt/mihomo-control" \
  "$ROOT/scripts/ddwrt/mihomo-tun-routes" \
  "$ROOT/scripts/ddwrt/mihomo-config.yaml" \
  "$ROOT/scripts/ddwrt/mihomo.env" \
  "$TARGET:$STAGE/"

echo "▶ 安装到 $BASE"
ssh "$TARGET" "mkdir -p '$BASE/bin' '$BASE/files' '$BASE/mihomo' '$BASE/dnsmasq' && \
  mv '$STAGE/baton-panel' '$BASE/bin/baton-panel' && \
  mv '$STAGE/mihomo' '$BASE/bin/mihomo' && \
  mv '$STAGE/baton-panel-control' '$BASE/bin/baton-panel-control' && \
  mv '$STAGE/ddwrt-startup' '$BASE/bin/ddwrt-startup' && \
  mv '$STAGE/mihomo-control' '$BASE/bin/mihomo-control' && \
  mv '$STAGE/mihomo-tun-routes' '$BASE/bin/mihomo-tun-routes' && \
  test -f '$BASE/config.yaml' || mv '$STAGE/config.ddwrt.yaml.example' '$BASE/config.yaml' && \
  test -f '$BASE/mihomo/config.yaml' || mv '$STAGE/mihomo-config.yaml' '$BASE/mihomo/config.yaml' && \
  test -f '$BASE/mihomo/mihomo.env' || mv '$STAGE/mihomo.env' '$BASE/mihomo/mihomo.env' && \
  chmod 0755 '$BASE/bin/baton-panel' '$BASE/bin/mihomo' '$BASE/bin/baton-panel-control' '$BASE/bin/ddwrt-startup' '$BASE/bin/mihomo-control' '$BASE/bin/mihomo-tun-routes' && \
  rm -rf '$STAGE'"

echo "▶ 启动面板"
ssh "$TARGET" "'$BASE/bin/baton-panel-control' restart"
echo "✓ 部署完成：访问 https://192.168.1.1:8080"
