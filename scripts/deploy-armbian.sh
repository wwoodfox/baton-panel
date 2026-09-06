#!/usr/bin/env bash
# Deploy the panel and a prepared, initially disabled Mihomo service to Armbian.
# Usage: ./scripts/deploy-armbian.sh root@192.168.1.2
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGET="${1:-root@192.168.1.2}"
BUILD="$ROOT/dist/armbian"
STAGE="/tmp/baton-panel-armbian-deploy"

echo "▶ 构建面板 (linux/arm64)"
GOOS=linux GOARCH=arm64 "$ROOT/scripts/build.sh" >/dev/null
mkdir -p "$BUILD"
mv "$ROOT/baton-panel" "$BUILD/baton-panel"

if [[ ! -x "$BUILD/mihomo" ]]; then
  echo "▶ 下载 Mihomo (linux/arm64)"
  "$ROOT/scripts/fetch-mihomo-arm64.sh" >/dev/null
fi

tar -C "$ROOT" -czf "$BUILD/deploy.tar.gz" \
  -C "$BUILD" baton-panel mihomo \
  -C "$ROOT" backend/config.armbian.yaml.example scripts/baton-panel.service \
  scripts/mihomo.service scripts/mihomo-transparent scripts/mihomo-transparent.env \
  scripts/mihomo-armbian-config.yaml

echo "▶ 上传部署包"
ssh "$TARGET" "rm -rf '$STAGE' && mkdir -p '$STAGE'"
scp "$BUILD/deploy.tar.gz" "$TARGET:$STAGE/deploy.tar.gz"

echo "▶ 安装服务"
ssh "$TARGET" "tar -xzf '$STAGE/deploy.tar.gz' -C '$STAGE' && \
  install -d -m 0755 /etc/baton-panel /etc/mihomo && \
  install -m 0755 '$STAGE/baton-panel' /usr/local/bin/baton-panel && \
  install -m 0755 '$STAGE/mihomo' /usr/local/bin/mihomo && \
  install -m 0755 '$STAGE/scripts/mihomo-transparent' /usr/local/sbin/mihomo-transparent && \
  install -m 0644 '$STAGE/scripts/baton-panel.service' /etc/systemd/system/baton-panel.service && \
  install -m 0644 '$STAGE/scripts/mihomo.service' /etc/systemd/system/mihomo.service && \
  if [ ! -f /etc/baton-panel/config.yaml ]; then install -m 0600 '$STAGE/backend/config.armbian.yaml.example' /etc/baton-panel/config.yaml; fi && \
  if [ ! -f /etc/mihomo/config.yaml ]; then install -m 0600 '$STAGE/scripts/mihomo-armbian-config.yaml' /etc/mihomo/config.yaml; fi && \
  if [ ! -f /etc/default/mihomo-transparent ]; then install -m 0644 '$STAGE/scripts/mihomo-transparent.env' /etc/default/mihomo-transparent; fi && \
  sed -i 's/^  device: Mihomo$/  device: baton-mihomo0/' /etc/mihomo/config.yaml && \
  sed -i 's/^MIHOMO_TUN_DEVICE=Mihomo$/MIHOMO_TUN_DEVICE=baton-mihomo0/' /etc/default/mihomo-transparent && \
  rm -rf '$STAGE' && systemctl daemon-reload && systemctl enable --now baton-panel && systemctl disable --now mihomo"

echo "▶ 检查部署结果"
ssh "$TARGET" "systemctl is-active --quiet baton-panel && ! systemctl is-enabled --quiet mihomo && /usr/local/bin/mihomo -t -f /etc/mihomo/config.yaml"
echo "✓ 部署完成：访问 https://192.168.199.1:8080"
