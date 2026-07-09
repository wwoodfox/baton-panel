# Baton Panel

本腾 U4（高通 410 / MSM8917）棒子的 Web 管理面板，适配已刷 Debian 的设备。

单二进制部署，前端资源通过 `embed.FS` 打包进后端可执行文件，运行时常驻内存目标 < 60MB，适合 1GB 内存的棒子。

## 技术栈

- **后端**：Go 1.22 + Gin + gopsutil + gorilla/websocket + creack/pty
- **前端**：React 18 + Vite + TypeScript + TailwindCSS + Recharts + xterm.js
- **界面**：现代深色科技风（深蓝黑底 + 青蓝渐变 + 毛玻璃卡片）

## 功能

### Phase 1（当前版本）
- **登录认证**：单用户 + JWT，首次登录强制改密
- **仪表盘**：CPU/内存/温度/磁盘/网络 实时图表（WebSocket 每 5 秒推送）
- **接口管理**：网络接口、默认路由、IP、流量与 USB 设备只读查看
- **来电提醒**：只读展示当前来电、未接来电和最近通话
- **文件管理**：文件上传下载、目录管理、局域网共享文字消息
- **终端**：基于 xterm.js + pty 的 Web Shell
- **系统**：密码修改、重启/关机

### Phase 2（规划中）
- 4G Modem 管理（AT 命令 + 拨号）
- WiFi 热点管理（hostapd）
- 文件管理器
- Docker 面板

## 构建

```bash
# 一键构建（默认交叉编译 linux/arm64）
./scripts/build.sh

# 仅本地调试构建（darwin/arm64）
cd backend && CGO_ENABLED=0 go build -o baton-panel ./cmd/baton-panel
```

构建产物：项目根目录的 `baton-panel` 单二进制（约 14MB）。

## 部署到棒子

```bash
# 1. 拷贝二进制和配置
scp baton-panel root@<棒子IP>:/usr/local/bin/
scp backend/config.yaml.example root@<棒子IP>:/etc/baton-panel/config.yaml
scp scripts/baton-panel.service root@<棒子IP>:/etc/systemd/system/

# 2. 在棒子上启动
ssh root@<棒子IP>
systemctl daemon-reload
systemctl enable --now baton-panel

# 3. 访问
# 浏览器打开 http://<棒子IP>:8080
# 默认账号 admin / admin（首次登录强制改密）
```

## 本地开发

```bash
# 终端 1：后端
cd backend && go run ./cmd/baton-panel

# 终端 2：前端（带代理到后端 8080）
cd frontend && npm run dev
# 访问 http://localhost:5173
```

## 目录结构

```
baton-panel/
├── backend/
│   ├── cmd/baton-panel/         # 入口
│   ├── internal/
│   │   ├── api/                 # HTTP 路由与 handler
│   │   ├── auth/                # JWT 认证
│   │   ├── config/              # YAML 配置
│   │   ├── service/system/      # 系统指标采集
│   │   └── ws/                  # WebSocket（仪表盘推送 + 终端）
│   ├── web/                     # embed.FS 嵌入前端
│   └── go.mod
├── frontend/
│   └── src/
│       ├── pages/               # Dashboard / Terminal / System / Login
│       ├── components/          # layout / ui
│       ├── api/                 # axios + WS hook
│       ├── store/               # zustand
│       └── lib/                 # 工具函数
├── scripts/
│   ├── build.sh                 # 一键构建
│   └── baton-panel.service      # systemd unit
└── README.md
```

## 资源占用

在 1GB 内存的棒子上：
- 后端进程常驻内存约 30-50MB
- 前端单 chunk，gzip 后约 264KB
- 无数据库依赖，配置存 YAML

## License

MIT
