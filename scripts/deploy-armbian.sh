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
  scripts/mihomo-armbian-config.yaml scripts/baton-hotspot scripts/baton-hotspot.service \
  scripts/panther-x2-hostapd.conf scripts/panther-x2-dnsmasq.conf scripts/99-baton-hotspot.conf

echo "▶ 上传部署包"
ssh "$TARGET" "rm -rf '$STAGE' && mkdir -p '$STAGE'"
scp "$BUILD/deploy.tar.gz" "$TARGET:$STAGE/deploy.tar.gz"

echo "▶ 安装服务"
ssh "$TARGET" "tar -xzf '$STAGE/deploy.tar.gz' -C '$STAGE' && \
  install -d -m 0755 /etc/baton-panel /etc/mihomo && \
  install -m 0755 '$STAGE/baton-panel' /usr/local/bin/baton-panel && \
  install -m 0755 '$STAGE/mihomo' /usr/local/bin/mihomo && \
  install -m 0755 '$STAGE/scripts/baton-hotspot' /usr/local/sbin/baton-hotspot && \
  install -d -m 0755 /etc/baton-hotspot/dnsmasq.d /etc/NetworkManager/conf.d && \
  install -m 0600 '$STAGE/scripts/panther-x2-hostapd.conf' /etc/baton-hotspot/hostapd.conf && \
  install -m 0644 '$STAGE/scripts/panther-x2-dnsmasq.conf' /etc/baton-hotspot/dnsmasq.conf && \
  install -m 0644 '$STAGE/scripts/99-baton-hotspot.conf' /etc/NetworkManager/conf.d/99-baton-hotspot.conf && \
  install -m 0755 '$STAGE/scripts/mihomo-transparent' /usr/local/sbin/mihomo-transparent && \
  install -m 0644 '$STAGE/scripts/baton-panel.service' /etc/systemd/system/baton-panel.service && \
  install -m 0644 '$STAGE/scripts/baton-hotspot.service' /etc/systemd/system/baton-hotspot.service && \
  install -m 0644 '$STAGE/scripts/mihomo.service' /etc/systemd/system/mihomo.service && \
  if [ ! -f /etc/baton-panel/config.yaml ]; then install -m 0600 '$STAGE/backend/config.armbian.yaml.example' /etc/baton-panel/config.yaml; fi && \
  if ! grep -A2 '^wifi:' /etc/baton-panel/config.yaml | grep -q '^  manager:'; then sed -i '/^wifi:/a\\  manager: "hostapd"' /etc/baton-panel/config.yaml; fi && \
  if [ ! -f /etc/mihomo/config.yaml ]; then install -m 0600 '$STAGE/scripts/mihomo-armbian-config.yaml' /etc/mihomo/config.yaml; fi && \
  if [ ! -f /etc/default/mihomo-transparent ]; then install -m 0644 '$STAGE/scripts/mihomo-transparent.env' /etc/default/mihomo-transparent; fi && \
  sed -i 's/^  device: Mihomo$/  device: baton-mihomo0/' /etc/mihomo/config.yaml && \
  sed -i 's/^MIHOMO_TUN_DEVICE=Mihomo$/MIHOMO_TUN_DEVICE=baton-mihomo0/' /etc/default/mihomo-transparent && \
  if command -v hostapd >/dev/null && command -v dnsmasq >/dev/null; then :; else echo '缺少 hostapd 或 dnsmasq，无法部署热点' >&2; exit 1; fi && \
  nmcli connection down PantherX2-AP 2>/dev/null || true; nmcli device set wlan0 managed no; \
  if [ -r /run/panther-hostapd.pid ]; then kill \$(cat /run/panther-hostapd.pid) 2>/dev/null || true; fi; \
  if [ -r /run/panther-dnsmasq.pid ]; then kill \$(cat /run/panther-dnsmasq.pid) 2>/dev/null || true; fi; \
  rm -rf '$STAGE' && systemctl daemon-reload && systemctl enable --now baton-hotspot baton-panel && systemctl disable --now mihomo"

echo "▶ 检查部署结果"
ssh "$TARGET" "systemctl is-active --quiet baton-panel baton-hotspot && ! systemctl is-enabled --quiet mihomo && /usr/local/bin/mihomo -t -f /etc/mihomo/config.yaml && iw dev wlan0 info"
echo "✓ 部署完成：访问 https://192.168.199.1:8080"
