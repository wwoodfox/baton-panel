#!/usr/bin/env bash
# Deploy to a DD-WRT router with a persistent /opt or /jffs data volume.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGET="${1:-my-ddwrt}"
BASE="${BATON_DDWRT_HOME:-/opt/baton-panel}"
BUILD="$ROOT/dist/ddwrt"
STAGE="/tmp/baton-panel-ddwrt-deploy"
PAYLOAD_DIR="$BASE/.baton-panel-deploy"
ARCHIVE="$(mktemp "${TMPDIR:-/tmp}/baton-panel-ddwrt.XXXXXX")"
trap 'rm -f "$ARCHIVE"' EXIT

for file in "$BUILD/baton-panel" "$BUILD/mihomo"; do
  if [[ ! -f "$file" ]]; then
    echo "缺少 $file；先执行 scripts/build-ddwrt.sh 和 scripts/fetch-mihomo-ddwrt.sh" >&2
    exit 1
  fi
done

echo "▶ 准备 DD-WRT 持久化目录"
ssh "$TARGET" "mkdir -p '$BASE' && test -w '$BASE'"

echo "▶ 上传部署文件"
ssh "$TARGET" "rm -rf '$STAGE' '$PAYLOAD_DIR' && mkdir -p '$STAGE' '$PAYLOAD_DIR'"
tar -czf "$ARCHIVE" \
  -C "$BUILD" baton-panel mihomo \
  -C "$ROOT/backend" config.ddwrt.yaml.example \
  -C "$ROOT/scripts/ddwrt" \
  baton-panel-control ddwrt-startup mihomo-control mihomo-tun-routes mihomo-config.yaml mihomo.env
scp "$ARCHIVE" "$TARGET:$STAGE/deploy.tar.gz"
ssh "$TARGET" "tar -xzf '$STAGE/deploy.tar.gz' -C '$PAYLOAD_DIR' && rm -f '$STAGE/deploy.tar.gz'"

echo "▶ 安装到 $BASE"
ssh "$TARGET" "mkdir -p '$BASE/bin' '$BASE/files' '$BASE/mihomo' '$BASE/dnsmasq' && \
  mv '$PAYLOAD_DIR/baton-panel' '$BASE/bin/baton-panel' && \
  mv '$PAYLOAD_DIR/mihomo' '$BASE/bin/mihomo' && \
  mv '$PAYLOAD_DIR/baton-panel-control' '$BASE/bin/baton-panel-control' && \
  mv '$PAYLOAD_DIR/ddwrt-startup' '$BASE/bin/ddwrt-startup' && \
  mv '$PAYLOAD_DIR/mihomo-control' '$BASE/bin/mihomo-control' && \
  mv '$PAYLOAD_DIR/mihomo-tun-routes' '$BASE/bin/mihomo-tun-routes' && \
  if [ ! -f '$BASE/config.yaml' ]; then cp '$PAYLOAD_DIR/config.ddwrt.yaml.example' '$BASE/config.yaml'; else \
    CONFIG_TMP='$BASE/config.yaml.tmp' && \
    sed 's|$BASE|/tmp/baton-panel|g; s|/opt/baton-panel|/tmp/baton-panel|g' '$BASE/config.yaml' > "\$CONFIG_TMP" && \
    mv "\$CONFIG_TMP" '$BASE/config.yaml'; fi && \
  if [ ! -f '$BASE/mihomo/config.yaml' ]; then mv '$PAYLOAD_DIR/mihomo-config.yaml' '$BASE/mihomo/config.yaml'; fi && \
  if [ ! -f '$BASE/mihomo/mihomo.env' ]; then mv '$PAYLOAD_DIR/mihomo.env' '$BASE/mihomo/mihomo.env'; fi && \
  chmod 0755 '$BASE/bin/baton-panel' '$BASE/bin/mihomo' '$BASE/bin/baton-panel-control' '$BASE/bin/ddwrt-startup' '$BASE/bin/mihomo-control' '$BASE/bin/mihomo-tun-routes' && \
  rm -rf '$STAGE' '$PAYLOAD_DIR'"

echo "▶ 启动面板"
ssh "$TARGET" "'$BASE/bin/baton-panel-control' restart"
echo "✓ 部署完成：访问 https://192.168.1.1:8080"
