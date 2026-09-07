import { useEffect, useState, useCallback } from 'react'
import { Wifi, WifiOff, RefreshCw, Power, Smartphone, Radio, Ban } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { getStatus, getDevices, start as startAP, stop as stopAP, restart as restartAP, kickDevice, type Hotspot, type ConnectedDevice } from '@/api/wifi'
import { cn, fmtBytes } from '@/lib/utils'

export default function WifiPage() {
  const [status, setStatus] = useState<Hotspot | null>(null)
  const [devices, setDevices] = useState<ConnectedDevice[]>([])
  const [loading, setLoading] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState('')
  const [showStart, setShowStart] = useState(false)
  const [ssid, setSsid] = useState('')
  const [password, setPassword] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const [s, d] = await Promise.all([getStatus(), getDevices()])
      setStatus(s)
      setDevices(d)
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '加载失败' })
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    // 每 5 秒刷新一次设备列表
    const t = setInterval(refresh, 5000)
    return () => clearInterval(t)
  }, [refresh])

  const handleStart = async () => {
    setBusy('start')
    setMsg(null)
    try {
      await startAP(ssid, password)
      setMsg({ ok: true, text: '热点已启动' })
      setShowStart(false)
      setSsid(''); setPassword('')
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '启动失败' })
    } finally {
      setBusy('')
    }
  }

  const startManagedHotspot = async () => {
    setBusy('start')
    setMsg(null)
    try {
      await startAP('', '')
      setMsg({ ok: true, text: '热点已启动' })
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '启动失败' })
    } finally {
      setBusy('')
    }
  }

  const handleStop = async () => {
    if (!confirm('确认关闭热点？已连接的设备会断开。')) return
    setBusy('stop')
    try {
      await stopAP()
      setMsg({ ok: true, text: '热点已关闭' })
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '关闭失败' })
    } finally {
      setBusy('')
    }
  }

  const handleRestart = async () => {
    if (!confirm('确认重启热点？')) return
    setBusy('restart')
    try {
      await restartAP()
      setMsg({ ok: true, text: '热点已重启' })
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '重启失败' })
    } finally {
      setBusy('')
    }
  }

  const handleKick = async (device: ConnectedDevice) => {
    const name = device.hostname || device.ip || device.mac
    if (!confirm(`确认断开设备 ${name}？设备可能会自动重连。`)) return
    setBusy(`kick-${device.mac}`)
    try {
      await kickDevice(device.mac)
      setMsg({ ok: true, text: '设备已断开' })
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '断开失败' })
    } finally {
      setBusy('')
    }
  }

  return (
    <>
      <PageHeader
        title="WiFi 热点"
        subtitle={status?.manager === 'hostapd' ? 'Hostapd 管理' : 'NetworkManager 管理'}
        icon={<Wifi size={18} />}
        actions={
          <button className="btn-ghost" onClick={refresh} disabled={loading}>
            <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新
          </button>
        }
      />
      <Page>
        {msg && (
          <div className={cn('text-sm rounded-lg px-3 py-2', msg.ok ? 'text-green-400 bg-green-500/10 border border-green-500/30' : 'text-red-400 bg-red-500/10 border border-red-500/30')}>
            {msg.text}
          </div>
        )}

        {/* 状态卡 */}
        <Card>
          <div className="flex items-center justify-between mb-4">
            <div className="flex items-center gap-2">
              {status?.active ? <Radio size={16} className="text-accent-cyan" /> : <WifiOff size={16} className="text-muted" />}
              <h3 className="text-sm font-medium text-gray-200">热点状态</h3>
            </div>
            <span className={cn(
              'text-xs px-2 py-0.5 rounded-full',
              status?.active ? 'text-green-400 bg-green-500/10 border border-green-500/30' : 'text-muted bg-bg-hover border border-bg-border',
            )}>
              {status?.active ? '运行中' : '已关闭'}
            </span>
          </div>

          {status?.active ? (
            <dl className="grid grid-cols-2 gap-y-3 text-sm">
              <InfoRow k="SSID" v={status.ssid} mono />
              <InfoRow k="接口" v={status.iface} mono />
              <InfoRow k="安全" v={status.security} />
              <InfoRow k="信道" v={status.channel ? `${status.channel}` : '-'} mono />
              <InfoRow k="网关 IP" v={status.ip} mono />
              <InfoRow k="模式" v={status.mode || 'ap'} />
            </dl>
          ) : (
            <p className="text-sm text-muted">热点未启用</p>
          )}

          <div className="flex gap-2 mt-5">
            {status?.active ? (
              <>
                <button className="btn-ghost" onClick={handleRestart} disabled={!!busy}>
                  <RefreshCw size={15} /> {busy === 'restart' ? '重启中…' : '重启'}
                </button>
                <button className="btn-ghost text-red-400 hover:text-red-300" onClick={handleStop} disabled={!!busy}>
                  <Power size={15} /> {busy === 'stop' ? '关闭中…' : '关闭热点'}
                </button>
              </>
            ) : status?.manager === 'hostapd' ? (
              <button className="btn-primary" onClick={startManagedHotspot} disabled={!!busy}>
                <Wifi size={15} /> {busy === 'start' ? '启动中…' : '启动热点'}
              </button>
            ) : (
              <button className="btn-primary" onClick={() => setShowStart(!showStart)} disabled={!!busy}>
                <Wifi size={15} /> 启动热点
              </button>
            )}
          </div>

          {/* 启动热点表单 */}
          {showStart && !status?.active && (
            <div className="mt-4 pt-4 border-t border-bg-border space-y-3">
              <div>
                <label className="label">SSID</label>
                <input className="input" value={ssid} onChange={(e) => setSsid(e.target.value)} placeholder="Baton-4G" />
              </div>
              <div>
                <label className="label">密码（留空为开放热点，WPA2 至少 8 位）</label>
                <input type="password" className="input" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="至少 8 位" />
              </div>
              <button className="btn-primary" onClick={handleStart} disabled={busy === 'start' || !ssid}>
                {busy === 'start' ? '启动中…' : '确认启动'}
              </button>
            </div>
          )}
        </Card>

        {/* 已连接设备 */}
        <Card>
          <div className="flex items-center gap-2 mb-4">
            <Smartphone size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">已连接设备 ({devices.length})</h3>
          </div>
          <div className="divide-y divide-bg-border">
            {devices.length === 0 && <p className="text-sm text-muted py-4 text-center">暂无设备连接</p>}
            {devices.map((d) => (
              <div key={d.mac} className="flex items-center gap-3 py-2.5">
                <div className="w-8 h-8 rounded-full bg-bg-hover flex items-center justify-center text-accent-cyan shrink-0">
                  <Smartphone size={14} />
                </div>
                <div className="flex-1 min-w-0">
                  <div className="text-sm text-gray-200 truncate">{d.hostname || d.mac}</div>
                  <div className="text-xs text-muted font-mono">{d.mac}</div>
                </div>
                <div className="text-right">
                  <div className="text-sm text-gray-300 font-mono">{d.ip || '-'}</div>
                  {(d.rxBytes > 0 || d.txBytes > 0) && (
                    <div className="text-xs text-muted font-mono">↓{fmtBytes(d.rxBytes)} ↑{fmtBytes(d.txBytes)}</div>
                  )}
                </div>
                <button
                  className="btn-ghost text-red-400 hover:text-red-300 shrink-0"
                  onClick={() => handleKick(d)}
                  disabled={busy === `kick-${d.mac}`}
                  title="断开设备"
                >
                  <Ban size={14} /> {busy === `kick-${d.mac}` ? '断开中…' : '断开'}
                </button>
              </div>
            ))}
          </div>
        </Card>
      </Page>
    </>
  )
}

function InfoRow({ k, v, mono }: { k: string; v: string; mono?: boolean }) {
  return (
    <>
      <dt className="text-xs text-muted">{k}</dt>
      <dd className={cn('text-sm text-gray-200', mono && 'font-mono')}>{v || '-'}</dd>
    </>
  )
}
