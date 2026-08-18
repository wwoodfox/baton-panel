import { useCallback, useEffect, useState, type FormEvent, type InputHTMLAttributes } from 'react'
import { CheckCircle2, CircleOff, Download, LocateFixed, MapPin, RefreshCw, Save, ShieldCheck, Trash2 } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { clearLocationEvents, getLocation, getLocationEvents, locationCertificateURL, setLocationEnabled, updateLocation, type LocationEvent, type LocationSettings, type LocationStatus } from '@/api/location'
import { cn } from '@/lib/utils'

const presets: Array<Omit<LocationSettings, 'enabled'>> = [
  { name: '英国伦敦', latitude: 51.5074, longitude: -0.1278, accuracy: 25, random_radius: 0 },
  { name: '中国香港', latitude: 22.3193, longitude: 114.1694, accuracy: 25, random_radius: 0 },
]

const emptySettings: LocationSettings = { enabled: false, name: '', latitude: 0, longitude: 0, accuracy: 25, random_radius: 0 }

export default function LocationPage() {
  const [status, setStatus] = useState<LocationStatus | null>(null)
  const [settings, setSettings] = useState<LocationSettings>(emptySettings)
  const [events, setEvents] = useState<LocationEvent[]>([])
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState('')
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const [next, nextEvents] = await Promise.all([getLocation(), getLocationEvents()])
      setStatus(next)
      setSettings(next)
      setEvents(nextEvents)
      setMessage(null)
    } catch (error: any) {
      setStatus(null)
      setMessage({ ok: false, text: error.response?.data?.error ?? '定位模块不可用' })
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { refresh() }, [refresh])

  const save = async (event: FormEvent) => {
    event.preventDefault()
    setBusy('save')
    setMessage(null)
    try {
      const next = await updateLocation(settings)
      setStatus(next)
      setSettings(next)
      setMessage({ ok: true, text: '位置已保存' })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '保存失败' })
    } finally {
      setBusy('')
    }
  }

  const toggle = async () => {
    const enabled = !status?.enabled
    if (enabled && !confirm('启用后会让热点 DNS 将 Apple 网络定位域名指向棒子。已连接的 iPhone 还需要安装并信任定位证书。确认启用？')) return
    setBusy('toggle')
    setMessage(null)
    try {
      const next = await setLocationEnabled(enabled)
      setStatus(next)
      setSettings(next)
      setMessage({ ok: true, text: enabled ? 'Apple 网络定位已开启' : 'Apple 网络定位已关闭' })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '设置失败' })
    } finally {
      setBusy('')
    }
  }

  const downloadCertificate = async () => {
    setBusy('certificate')
    setMessage(null)
    try {
      const anchor = document.createElement('a')
      anchor.href = locationCertificateURL()
      anchor.click()
      window.setTimeout(refresh, 600)
      setMessage({ ok: true, text: '证书配置已下载' })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '证书下载失败' })
    } finally {
      setBusy('')
    }
  }

  const clearEvents = async () => {
    if (!events.length || !confirm('清空全部定位记录？此操作不能恢复。')) return
    setBusy('clear-events')
    setMessage(null)
    try {
      const removed = await clearLocationEvents()
      setEvents([])
      setMessage({ ok: true, text: `已清空 ${removed} 条定位记录` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '清空定位记录失败' })
    } finally {
      setBusy('')
    }
  }

  const applyPreset = (preset: Omit<LocationSettings, 'enabled'>) => {
    setSettings((current) => ({ ...current, ...preset }))
  }

  return (
    <>
      <PageHeader
        title="Apple 网络定位"
        subtitle="仅影响连接热点的 iPhone/iPad 网络定位"
        icon={<LocateFixed size={18} />}
        actions={<button className="btn-ghost" onClick={refresh} disabled={loading || !!busy}><RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新</button>}
      />
      <Page>
        {message && <div className={cn('text-sm rounded-lg px-3 py-2 border', message.ok ? 'text-green-400 bg-green-500/10 border-green-500/30' : 'text-red-400 bg-red-500/10 border-red-500/30')}>{message.text}</div>}

        <Card>
          <div className="flex items-center justify-between gap-4">
            <div className="flex items-center gap-2">
              {status?.enabled ? <CheckCircle2 size={16} className="text-green-400" /> : <CircleOff size={16} className="text-muted" />}
              <h3 className="text-sm font-medium text-gray-200">定位拦截</h3>
            </div>
            <button type="button" role="switch" aria-checked={status?.enabled ?? false} aria-label="Apple 网络定位开关" title={status?.enabled ? '关闭 Apple 网络定位' : '开启 Apple 网络定位'} onClick={toggle} disabled={!status || !!busy} className={cn('relative h-6 w-11 shrink-0 rounded-full p-0.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50', status?.enabled ? 'bg-green-500' : 'bg-bg-hover border border-bg-border')}>
              <span className={cn('block h-5 w-5 rounded-full bg-white shadow-sm transition-transform', status?.enabled ? 'translate-x-5' : 'translate-x-0')} />
            </button>
          </div>
          <div className="mt-5 grid sm:grid-cols-2 gap-y-3 text-sm max-w-2xl">
            <div className="text-xs text-muted">热点地址</div><div className="font-mono text-gray-200">{status?.hotspot_ip || '-'}</div>
            <div className="text-xs text-muted">定位证书</div><div className="text-gray-200">{status?.certificate_ok ? '已生成' : '未生成'}</div>
            <div className="text-xs text-muted">DNS 规则</div><div className="text-gray-200">{status?.dns_configured ? '已配置' : '未配置'}</div>
          </div>
        </Card>

        <Card>
          <div className="flex items-center justify-between gap-4">
            <div className="flex items-center gap-2"><LocateFixed size={16} className="text-accent-cyan" /><h3 className="text-sm font-medium text-gray-200">定位记录</h3></div>
            <button type="button" className="btn-ghost text-red-400 hover:text-red-300" onClick={clearEvents} disabled={!events.length || !!busy} title="清空定位记录"><Trash2 size={15} /> 清空</button>
          </div>
          {!events.length ? <p className="mt-4 text-sm text-muted">尚未收到 Apple 网络定位请求。</p> : <div className="mt-4 overflow-x-auto"><table className="w-full min-w-[680px] text-sm"><thead className="text-left text-xs text-muted border-b border-bg-border"><tr><th className="pb-2 font-medium">时间</th><th className="pb-2 font-medium">客户端</th><th className="pb-2 font-medium">请求域名</th><th className="pb-2 font-medium">目标位置</th><th className="pb-2 font-medium">结果</th></tr></thead><tbody>{events.map((event, index) => <tr key={`${event.at}-${event.client_ip}-${index}`} className="border-b border-bg-border/60 last:border-0"><td className="py-3 whitespace-nowrap text-gray-300">{formatTime(event.at)}</td><td className="py-3 font-mono text-xs text-gray-300">{event.client_ip || '-'}</td><td className="py-3 text-gray-300">{event.host}</td><td className="py-3 text-gray-300">{event.target_name || `${event.latitude.toFixed(5)}, ${event.longitude.toFixed(5)}`}</td><td className="py-3"><EventResult event={event} /></td></tr>)}</tbody></table></div>}
        </Card>

        <form onSubmit={save}>
          <Card>
            <div className="flex items-center gap-2 mb-4"><MapPin size={16} className="text-accent-cyan" /><h3 className="text-sm font-medium text-gray-200">目标位置</h3></div>
            <div className="flex flex-wrap gap-2 mb-5">
              {presets.map((preset) => <button key={preset.name} type="button" className="btn-ghost" onClick={() => applyPreset(preset)} disabled={!!busy}>{preset.name}</button>)}
            </div>
            <div className="grid md:grid-cols-2 gap-4">
              <Field label="名称" value={settings.name} onChange={(value) => setSettings({ ...settings, name: value })} placeholder="例如：英国伦敦" />
              <Field label="精度（米）" type="number" value={settings.accuracy} onChange={(value) => setSettings({ ...settings, accuracy: Number(value) })} min="1" max="10000" />
              <Field label="纬度" type="number" value={settings.latitude} onChange={(value) => setSettings({ ...settings, latitude: Number(value) })} step="any" min="-90" max="90" />
              <Field label="经度" type="number" value={settings.longitude} onChange={(value) => setSettings({ ...settings, longitude: Number(value) })} step="any" min="-180" max="180" />
              <Field label="随机半径（米）" type="number" value={settings.random_radius} onChange={(value) => setSettings({ ...settings, random_radius: Number(value) })} min="0" max="10000" />
            </div>
            <div className="mt-5 flex justify-end"><button className="btn-primary" type="submit" disabled={!!busy}>{busy === 'save' ? <RefreshCw size={15} className="animate-spin" /> : <Save size={15} />} 保存位置</button></div>
          </Card>
        </form>

        <Card>
          <div className="flex items-center justify-between gap-4">
            <div className="flex items-center gap-2"><ShieldCheck size={16} className="text-accent-cyan" /><h3 className="text-sm font-medium text-gray-200">iPhone 信任证书</h3></div>
            <button type="button" className="btn-ghost" onClick={downloadCertificate} disabled={!!busy}>{busy === 'certificate' ? <RefreshCw size={15} className="animate-spin" /> : <Download size={15} />} 下载</button>
          </div>
          <p className="mt-3 text-sm text-muted">在每台 iPhone/iPad 安装证书后，还要到“设置 - 通用 - 关于本机 - 证书信任设置”开启完全信任。GPS 信号强时，系统可能优先使用真实 GPS。</p>
        </Card>
      </Page>
    </>
  )
}

function EventResult({ event }: { event: LocationEvent }) {
  if (event.result === 'patched') return <span className="text-green-400">已修改{event.locations_patched > 1 ? `（${event.locations_patched} 处）` : ''}</span>
  if (event.result === 'passthrough') return <span className="text-amber-400" title={event.error}>未识别定位数据</span>
  return <span className="text-red-400" title={event.error}>{event.result === 'disabled' ? '模块未启用' : '请求失败'}</span>
}

function formatTime(value: string) {
  const time = new Date(value)
  return Number.isNaN(time.valueOf()) ? '-' : time.toLocaleString('zh-CN', { hour12: false })
}

function Field({ label, value, onChange, type = 'text', ...props }: { label: string; value: string | number; onChange: (value: string) => void; type?: string } & Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange'>) {
  return <label><span className="label">{label}</span><input className="input" type={type} value={value} onChange={(event) => onChange(event.target.value)} required {...props} /></label>
}
