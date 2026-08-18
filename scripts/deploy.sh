#!/usr/bin/env bash
# baton-panel 一键部署到棒子
# 用法：./scripts/deploy.sh <user@host>
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGET="${1:-root@baton}"

echo "▶ 构建前端 + 后端 (linux/arm64)"
"$ROOT/scripts/build.sh" >/dev/null

echo "▶ 上传文件到 ${TARGET}"
ssh "$TARGET" "mkdir -p /etc/baton-panel"
scp "$ROOT/baton-panel" "$TARGET:/usr/local/bin/baton-panel"
if ! ssh "$TARGET" 'test -f /etc/baton-panel/config.yaml'; then
  scp "$ROOT/backend/config.yaml.example" "$TARGET:/etc/baton-panel/config.yaml"
else
  echo "▶ 保留设备现有配置"
fi
scp "$ROOT/scripts/baton-panel.service" "$TARGET:/etc/systemd/system/baton-panel.service"

echo "▶ 启动服务"
ssh "$TARGET" 'systemctl daemon-reload && systemctl enable --now baton-panel && sleep 1 && systemctl is-active baton-panel && echo "---" && systemctl status baton-panel --no-pager -l | head -15'

echo ""
echo "✓ 部署完成，访问 http://$(ssh "$TARGET" 'hostname -I' | awk '{print $1}'):8080"
echo "  默认账号 admin / admin（首次登录强制改密）"
