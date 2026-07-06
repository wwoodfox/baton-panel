import { Area, AreaChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { LayoutDashboard, Cpu, MemoryStick, HardDrive, Thermometer, Activity, Network } from 'lucide-react'
import { useStatsWS } from '@/api/useStatsWS'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { fmtBytes, fmtPct, fmtRate, fmtTime, fmtUptime, cn } from '@/lib/utils'

export default function Dashboard() {
  const { stats, history, connected } = useStatsWS()

  // 计算网络速率：相邻两次采样的流量差 / 采样间隔
  const netRate = (() => {
    if (history.length < 2) return { up: 0, down: 0 }
    const cur = history[history.length - 1]
    const prev = history[history.length - 2]
    const elapsed = Math.max(1, cur.ts - prev.ts)
    let up = 0, down = 0
    for (const n of cur.net) {
      const p = prev.net.find((x) => x.name === n.name)
      if (!p) continue
      up += n.bytes_sent - p.bytes_sent
      down += n.bytes_recv - p.bytes_recv
    }
    return { up: Math.max(0, up / elapsed), down: Math.max(0, down / elapsed) }
  })()

  const chartData = history.map((s) => ({
    t: fmtTime(s.ts),
    cpu: Number(s.cpu.usage.toFixed(1)),
    mem: Number(s.mem.used_percent.toFixed(1)),
  }))

  return (
    <>
      <PageHeader
        title="仪表盘"
        subtitle="系统实时状态"
        icon={<LayoutDashboard size={18} />}
        actions={
          <div className="flex items-center gap-2 text-xs">
            <span className={cn('w-2 h-2 rounded-full', connected ? 'bg-green-400 shadow-glow-cyan' : 'bg-red-400')} />
            <span className={connected ? 'text-green-400' : 'text-red-400'}>
              {connected ? '已连接' : '断开'}
            </span>
          </div>
        }
      />
      <Page>
        {/* 指标卡 */}
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
          <MetricCard
            icon={<Cpu size={18} />}
            label="CPU"
            value={fmtPct(stats?.cpu.usage ?? 0)}
            sub={`${stats?.cpu.cores ?? '-'} 核`}
            accent="blue"
          />
          <MetricCard
            icon={<MemoryStick size={18} />}
            label="内存"
            value={fmtPct(stats?.mem.used_percent ?? 0)}
            sub={`${fmtBytes(stats?.mem.used ?? 0)} / ${fmtBytes(stats?.mem.total ?? 0)}`}
            accent="cyan"
          />
          <MetricCard
            icon={<Network size={18} />}
            label="网络 ↑"
            value={fmtRate(netRate.up)}
            sub={`↓ ${fmtRate(netRate.down)}`}
            accent="blue"
          />
          <MetricCard
            icon={<Thermometer size={18} />}
            label="温度"
            value={stats?.temps?.length ? `${stats.temps[0].temp.toFixed(1)}°C` : 'N/A'}
            sub={stats?.temps?.[0]?.sensor ?? ''}
            accent="cyan"
          />
        </div>

        {/* CPU / 内存 折线 */}
        <Card>
          <div className="flex items-center gap-2 mb-4">
            <Activity size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">CPU & 内存使用率</h3>
          </div>
          <div className="h-56">
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={chartData} margin={{ top: 5, right: 5, bottom: 0, left: -20 }}>
                <defs>
                  <linearGradient id="gCpu" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="#3b82f6" stopOpacity={0.5} />
                    <stop offset="100%" stopColor="#3b82f6" stopOpacity={0} />
                  </linearGradient>
                  <linearGradient id="gMem" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="#06b6d4" stopOpacity={0.5} />
                    <stop offset="100%" stopColor="#06b6d4" stopOpacity={0} />
                  </linearGradient>
                </defs>
                <XAxis dataKey="t" tick={{ fill: '#6b7a99', fontSize: 10 }} interval="preserveStartEnd" minTickGap={50} />
                <YAxis domain={[0, 100]} tick={{ fill: '#6b7a99', fontSize: 10 }} unit="%" />
                <Tooltip
                  contentStyle={{ background: '#111726', border: '1px solid #1f2a44', borderRadius: 8, fontSize: 12 }}
                  labelStyle={{ color: '#9ca3af' }}
                />
                <Area type="monotone" dataKey="cpu" name="CPU" stroke="#3b82f6" strokeWidth={2} fill="url(#gCpu)" />
                <Area type="monotone" dataKey="mem" name="内存" stroke="#06b6d4" strokeWidth={2} fill="url(#gMem)" />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        </Card>

        {/* 磁盘 & 主机信息 */}
        <div className="grid lg:grid-cols-2 gap-4">
          <Card>
            <div className="flex items-center gap-2 mb-4">
              <HardDrive size={16} className="text-accent-cyan" />
              <h3 className="text-sm font-medium text-gray-200">磁盘</h3>
            </div>
            <div className="space-y-3">
              {(stats?.disks ?? []).map((d) => (
                <div key={d.mount}>
                  <div className="flex justify-between text-xs mb-1">
                    <span className="font-mono text-gray-300">{d.mount}</span>
                    <span className="text-muted">
                      {fmtBytes(d.used)} / {fmtBytes(d.total)}
                    </span>
                  </div>
                  <div className="h-1.5 bg-bg-base rounded-full overflow-hidden">
                    <div
                      className="h-full bg-gradient-accent"
                      style={{ width: `${Math.min(100, d.used_percent)}%` }}
                    />
                  </div>
                </div>
              ))}
              {!stats?.disks?.length && <p className="text-xs text-muted">无数据</p>}
            </div>
          </Card>

          <Card>
            <div className="flex items-center gap-2 mb-4">
              <Activity size={16} className="text-accent-cyan" />
              <h3 className="text-sm font-medium text-gray-200">主机信息</h3>
            </div>
            <dl className="grid grid-cols-2 gap-y-2 text-xs">
              <InfoRow k="主机名" v={stats?.host.hostname} />
              <InfoRow k="运行时长" v={stats ? fmtUptime(stats.uptime) : '-'} />
              <InfoRow k="系统" v={stats?.host.platform} />
              <InfoRow k="架构" v={stats?.host.kernel_arch} />
              <InfoRow k="内核" v={stats?.host.kernel_version} />
              <InfoRow k="负载" v={stats ? `${stats.load.load1.toFixed(2)} / ${stats.load.load5.toFixed(2)} / ${stats.load.load15.toFixed(2)}` : '-'} />
            </dl>
          </Card>
        </div>
      </Page>
    </>
  )
}

function MetricCard({
  icon,
  label,
  value,
  sub,
  accent,
}: {
  icon: React.ReactNode
  label: string
  value: string
  sub: string
  accent: 'blue' | 'cyan'
}) {
  return (
    <Card className="p-4">
      <div className="flex items-center justify-between mb-2">
        <span className="text-xs text-muted">{label}</span>
        <span className={accent === 'blue' ? 'text-accent-blue' : 'text-accent-cyan'}>{icon}</span>
      </div>
      <div className="stat-value">{value}</div>
      <div className="text-xs text-muted mt-1 font-mono">{sub}</div>
    </Card>
  )
}

function InfoRow({ k, v }: { k: string; v?: string }) {
  return (
    <>
      <dt className="text-muted">{k}</dt>
      <dd className="text-gray-300 font-mono truncate">{v ?? '-'}</dd>
    </>
  )
}
