import { useCallback, useEffect, useMemo, useState } from 'react'
import { Activity, Radio, RefreshCw, ShieldCheck, Trash2 } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { clearWiFiCallingEvents, getWiFiCalling, getWiFiCallingEvents, type WiFiCallingDevice, type WiFiCallingEvent, type WiFiCallingHealth } from '@/api/wificalling'
import { getDevices, type ConnectedDevice } from '@/api/wifi'
import { cn } from '@/lib/utils'

export default function WifiCallingPage() {
  const [devices, setDevices] = useState<WiFiCallingDevice[]>([])
	const [health, setHealth] = useState<WiFiCallingHealth>({ mihomo_api_reachable: false, active_epdg_hosts: 0, attribution: 'no_active_epdg' })
  const [events, setEvents] = useState<WiFiCallingEvent[]>([])
  const [wifiDevices, setWifiDevices] = useState<ConnectedDevice[]>([])
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)

  const names = useMemo(() => new Map(wifiDevices.map((device) => [device.ip, device.hostname || device.mac])), [wifiDevices])

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const [nextStatus, nextEvents, nextWifiDevices] = await Promise.all([getWiFiCalling(), getWiFiCallingEvents(), getDevices()])
      setDevices(nextStatus.devices)
		setHealth(nextStatus.health)
      setEvents(nextEvents)
      setWifiDevices(nextWifiDevices)
      setMessage(null)
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? 'Wi-Fi Calling 监控不可用' })
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    const timer = window.setInterval(refresh, 2000)
    return () => window.clearInterval(timer)
  }, [refresh])

  const clearEvents = async () => {
    if (!events.length || !confirm('清空全部 Wi-Fi Calling 记录？此操作不能恢复。')) return
    setBusy(true)
    try {
      const removed = await clearWiFiCallingEvents()
      setEvents([])
      setMessage({ ok: true, text: `已清空 ${removed} 条记录` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '清空记录失败' })
    } finally {
      setBusy(false)
    }
  }

  return <>
    <PageHeader title="Wi-Fi Calling" subtitle="IPSec 隧道状态" icon={<Radio size={18} />} actions={<button className="btn-ghost" onClick={refresh} disabled={loading || busy}><RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新</button>} />
    <Page>
      {message && <div className={cn('text-sm rounded-lg px-3 py-2 border', message.ok ? 'text-green-400 bg-green-500/10 border-green-500/30' : 'text-red-400 bg-red-500/10 border-red-500/30')}>{message.text}</div>}

		<Card>
		  <div className="flex items-center gap-2 mb-3"><Activity size={16} className="text-accent-cyan" /><h3 className="text-sm font-medium text-gray-200">监控健康</h3></div>
		  <div className="grid gap-3 text-sm sm:grid-cols-3"><Metric label="mihomo 控制接口" value={health.mihomo_api_reachable ? '可用' : '不可用'} ok={health.mihomo_api_reachable} /><Metric label="活跃 ePDG" value={health.active_epdg_hosts ? `${health.active_epdg_hosts} 个` : '未发现'} ok={health.active_epdg_hosts > 0} /><Metric label="设备归属" value={health.attribution === 'matched' ? '已唯一匹配' : health.attribution === 'ambiguous' ? '多个目标，未归属' : '等待隧道'} ok={health.attribution === 'matched'} /></div>
		</Card>

      <Card>
        <div className="flex items-center gap-2 mb-4"><ShieldCheck size={16} className="text-accent-cyan" /><h3 className="text-sm font-medium text-gray-200">设备隧道</h3></div>
        {!devices.length ? <p className="text-sm text-muted py-4">未检测到 Wi-Fi Calling 隧道。</p> : <div className="overflow-x-auto"><table className="w-full min-w-[960px] text-sm"><thead className="text-left text-xs text-muted border-b border-bg-border"><tr><th className="pb-2 font-medium">设备</th><th className="pb-2 font-medium">实际 ePDG / 本地 TUN</th><th className="pb-2 font-medium">节点</th><th className="pb-2 font-medium">状态</th><th className="pb-2 font-medium">UDP 500</th><th className="pb-2 font-medium">UDP 4500</th><th className="pb-2 font-medium">ASSURED</th><th className="pb-2 font-medium">双向流量</th><th className="pb-2 font-medium">最后活动</th></tr></thead><tbody>{devices.map((device) => <tr key={`${device.ip}-${device.endpoint}`} className="border-b border-bg-border/60 last:border-0"><td className="py-3"><div className="text-gray-200">{names.get(device.ip) || device.ip}</div><div className="font-mono text-xs text-muted">{device.ip}</div></td><td className="py-3"><EndpointDetails endpoint={device.endpoint} epdgHost={device.epdg_host} epdgAddress={device.epdg_address} /></td><td className="py-3 text-xs text-gray-300">{device.proxy_node || '-'}</td><td className="py-3"><StateBadge state={device.state} /></td><td className="py-3 text-gray-300">{device.ike_seen ? '已见' : '-'}</td><td className="py-3 text-gray-300">{device.nat_t_seen ? '已见' : '-'}</td><td className="py-3">{device.assured ? <span className="text-green-400">是</span> : <span className="text-muted">否</span>}</td><td className="py-3"><TrafficDetails sent={device.bytes_sent} received={device.bytes_received} deltaSent={device.delta_sent} deltaReceived={device.delta_received} /></td><td className="py-3 text-gray-300 whitespace-nowrap">{formatTime(device.last_activity)}</td></tr>)}</tbody></table></div>}
      </Card>

      <Card>
        <div className="flex items-center justify-between gap-4"><div className="flex items-center gap-2"><Activity size={16} className="text-accent-cyan" /><h3 className="text-sm font-medium text-gray-200">隧道记录</h3></div><button type="button" className="btn-ghost text-red-400 hover:text-red-300" onClick={clearEvents} disabled={!events.length || busy} title="清空隧道记录"><Trash2 size={15} /> 清空</button></div>
        {!events.length ? <p className="mt-4 text-sm text-muted">尚无状态变化记录。</p> : <div className="mt-4 overflow-x-auto"><table className="w-full min-w-[840px] text-sm"><thead className="text-left text-xs text-muted border-b border-bg-border"><tr><th className="pb-2 font-medium">时间</th><th className="pb-2 font-medium">设备</th><th className="pb-2 font-medium">实际 ePDG / 本地 TUN</th><th className="pb-2 font-medium">节点</th><th className="pb-2 font-medium">事件</th><th className="pb-2 font-medium">流量 / 时长</th></tr></thead><tbody>{events.map((event, index) => <tr key={`${event.at}-${event.ip}-${index}`} className="border-b border-bg-border/60 last:border-0"><td className="py-3 text-gray-300 whitespace-nowrap">{formatTime(event.at)}</td><td className="py-3"><div className="text-gray-200">{names.get(event.ip) || event.ip}</div><div className="font-mono text-xs text-muted">{event.ip}</div></td><td className="py-3"><EndpointDetails endpoint={event.endpoint} epdgHost={event.epdg_host} epdgAddress={event.epdg_address} /></td><td className="py-3 text-xs text-gray-300">{event.proxy_node || '-'}</td><td className="py-3"><EventLabel event={event} /></td><td className="py-3"><EventTraffic event={event} /></td></tr>)}</tbody></table></div>}
      </Card>
    </Page>
  </>
}

function StateBadge({ state }: { state: WiFiCallingDevice['state'] }) {
  const labels = { negotiating: '正在协商', nat_t_seen: 'NAT-T 已见', tunnel_active: '隧道活跃', registered: '隧道活跃' }
  const styles = { negotiating: 'text-amber-400', nat_t_seen: 'text-cyan-300', tunnel_active: 'text-cyan-300', registered: 'text-cyan-300' }
  return <span className={styles[state]}>{labels[state]}</span>
}

function EventLabel({ event }: { event: WiFiCallingEvent }) {
  const labels = {
    observed: '监控启动时发现',
    handshake_started: '开始协商',
    handshake_succeeded: '隧道已建立',
    handshake_failed: '协商失败',
    sustained_traffic: '持续加密流量',
    session_ended: '隧道已结束',
    state_changed: '状态变更',
  }
  const activity = event.activity || (event.kind === 'ended' ? 'session_ended' : event.kind === 'detected' ? 'handshake_started' : event.kind === 'observed' ? 'observed' : 'state_changed')
  const state = event.state === 'tunnel_active' || event.state === 'registered' ? '隧道活跃' : event.state === 'nat_t_seen' ? 'NAT-T 已见' : '正在协商'
  const detail = activity === 'sustained_traffic' ? '，可能响铃或通话；无法识别号码、方向或短信' : `：${state}`
  return <span className={activity === 'handshake_failed' ? 'text-amber-400' : event.state === 'tunnel_active' || event.state === 'registered' ? 'text-cyan-300' : 'text-gray-300'}>{labels[activity as keyof typeof labels] || '状态变更'}{detail}</span>
}

function EndpointDetails({ endpoint, epdgHost, epdgAddress }: { endpoint: string; epdgHost?: string; epdgAddress?: string }) {
  return <div className="font-mono text-xs leading-5"><div className="text-gray-200">{epdgHost || '实际 ePDG 暂不可用'}</div>{epdgAddress && <div className="text-muted">{epdgAddress}</div>}<div className="text-muted">TUN {endpoint || '-'}</div></div>
}

function Metric({ label, value, ok }: { label: string; value: string; ok: boolean }) {
  return <div><div className="text-xs text-muted">{label}</div><div className={ok ? 'mt-1 text-gray-200' : 'mt-1 text-amber-400'}>{value}</div></div>
}

function TrafficDetails({ sent, received, deltaSent, deltaReceived }: { sent: number; received: number; deltaSent: number; deltaReceived: number }) {
  return <div className="font-mono text-xs leading-5 text-gray-300"><div>{formatBytes(sent)} ↑ / {formatBytes(received)} ↓</div><div className="text-muted">+{formatBytes(deltaSent)} / +{formatBytes(deltaReceived)}</div></div>
}

function EventTraffic({ event }: { event: WiFiCallingEvent }) {
  const duration = event.duration_seconds ? ` · ${formatDuration(event.duration_seconds)}` : ''
  if (!event.bytes_sent && !event.bytes_received && !duration) return <span className="text-muted">-</span>
  return <span className="font-mono text-xs text-gray-300">{formatBytes(event.bytes_sent || 0)} ↑ / {formatBytes(event.bytes_received || 0)} ↓{duration}</span>
}

function formatBytes(value: number) {
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / (1024 * 1024)).toFixed(1)} MB`
}

function formatDuration(value: number) {
  const minutes = Math.floor(value / 60)
  const seconds = value % 60
  return minutes ? `${minutes} 分 ${seconds} 秒` : `${seconds} 秒`
}

function formatTime(value: string) {
  const time = new Date(value)
  return Number.isNaN(time.valueOf()) ? '-' : time.toLocaleString('zh-CN', { hour12: false })
}
