import { useCallback, useEffect, useState } from 'react'
import { Cable, CheckCircle2, CircleOff, Network, RefreshCw, Router, Usb, Wifi, Radio } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { getInterfaceSnapshot, type InterfaceSnapshot, type NetworkInterface, type USBDevice } from '@/api/interfaces'
import { cn, fmtBytes } from '@/lib/utils'

const typeLabels: Record<NetworkInterface['type'], string> = {
  loopback: 'Loopback',
  wifi: 'WiFi',
  cellular: '蜂窝',
  ethernet: '以太网',
  unknown: '未知',
}

const typeIcons: Record<NetworkInterface['type'], React.ReactNode> = {
  loopback: <Router size={15} />,
  wifi: <Wifi size={15} />,
  cellular: <Radio size={15} />,
  ethernet: <Cable size={15} />,
  unknown: <Network size={15} />,
}

export default function InterfacesPage() {
  const [snapshot, setSnapshot] = useState<InterfaceSnapshot>({ network: [], usb: [] })
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      setSnapshot(await getInterfaceSnapshot())
    } catch (e: any) {
      setError(e.response?.data?.error ?? '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { refresh() }, [refresh])

  return (
    <>
      <PageHeader
        title="接口管理"
        subtitle={`${snapshot.network.length} 个网络接口 / ${snapshot.usb.length} 个 USB 设备`}
        icon={<Network size={18} />}
        actions={
          <button className="btn-ghost" onClick={refresh} disabled={loading}>
            <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新
          </button>
        }
      />
      <Page>
        {error && (
          <div className="text-sm rounded-lg px-3 py-2 text-red-400 bg-red-500/10 border border-red-500/30">
            {error}
          </div>
        )}

        <Card>
          <div className="flex items-center gap-2 mb-4">
            <Network size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">网络接口</h3>
          </div>
          <div className="grid xl:grid-cols-2 gap-3">
            {snapshot.network.length === 0 && <p className="text-sm text-muted">无网络接口数据</p>}
            {snapshot.network.map((item) => <NetworkCard key={item.name} item={item} />)}
          </div>
        </Card>

        <Card>
          <div className="flex items-center gap-2 mb-4">
            <Usb size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">USB 设备</h3>
          </div>
          <div className="divide-y divide-bg-border">
            {snapshot.usb.length === 0 && <p className="text-sm text-muted py-4 text-center">无 USB 设备数据</p>}
            {snapshot.usb.map((item) => <USBRow key={item.path} item={item} />)}
          </div>
        </Card>
      </Page>
    </>
  )
}

function NetworkCard({ item }: { item: NetworkInterface }) {
  return (
    <div className="rounded-lg border border-bg-border bg-bg-base/40 p-3">
      <div className="flex items-start justify-between gap-3 mb-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="text-accent-cyan">{typeIcons[item.type]}</span>
            <h4 className="text-sm font-medium text-gray-100 font-mono truncate">{item.name}</h4>
            {item.defaultRoute && <Badge text="默认出口" tone="cyan" />}
          </div>
          <div className="mt-1 text-xs text-muted">{typeLabels[item.type]}</div>
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          {item.up ? (
            <CheckCircle2 size={14} className="text-green-400" />
          ) : (
            <CircleOff size={14} className="text-muted" />
          )}
          <span className={cn('text-xs', item.up ? 'text-green-400' : 'text-muted')}>
            {item.operState || (item.up ? 'up' : 'down')}
          </span>
        </div>
      </div>

      <dl className="grid grid-cols-2 gap-y-2 text-sm">
        <InfoRow k="Carrier" v={item.carrier ? '有链路' : '-'} />
        <InfoRow k="MTU" v={item.mtu ? `${item.mtu}` : '-'} mono />
        <InfoRow k="MAC" v={item.mac || '-'} mono wide />
        <InfoRow k="IPv4" v={item.ipv4.length ? item.ipv4.join('\n') : '-'} mono wide />
        <InfoRow k="IPv6" v={item.ipv6.length ? item.ipv6.join('\n') : '-'} mono wide />
      </dl>

      <div className="mt-3 pt-3 border-t border-bg-border grid grid-cols-2 gap-2 text-xs">
        <div className="text-muted">接收 <span className="text-gray-300 font-mono">{fmtBytes(item.rxBytes)}</span></div>
        <div className="text-muted text-right">发送 <span className="text-gray-300 font-mono">{fmtBytes(item.txBytes)}</span></div>
      </div>
    </div>
  )
}

function USBRow({ item }: { item: USBDevice }) {
  const title = [item.manufacturer, item.product].filter(Boolean).join(' ') || item.path
  return (
    <div className="py-3 flex items-start gap-3">
      <div className="w-8 h-8 rounded-lg bg-bg-hover flex items-center justify-center text-accent-cyan shrink-0">
        <Usb size={15} />
      </div>
      <div className="flex-1 min-w-0">
        <div className="text-sm text-gray-200 truncate">{title}</div>
        <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted font-mono">
          <span>{item.vendorId}:{item.productId}</span>
          <span>bus {item.bus || '-'} / dev {item.device || '-'}</span>
          <span>{item.path}</span>
        </div>
      </div>
      <div className="text-right shrink-0">
        <Badge text={item.driver || '无驱动'} tone={item.driver ? 'cyan' : 'muted'} />
      </div>
    </div>
  )
}

function InfoRow({ k, v, mono, wide }: { k: string; v: string; mono?: boolean; wide?: boolean }) {
  return (
    <>
      <dt className={cn('text-xs text-muted', wide && 'col-span-2')}>{k}</dt>
      <dd className={cn('text-sm text-gray-200 whitespace-pre-wrap break-words', mono && 'font-mono', wide && 'col-span-2 -mt-1')}>
        {v}
      </dd>
    </>
  )
}

function Badge({ text, tone }: { text: string; tone: 'cyan' | 'muted' }) {
  return (
    <span className={cn(
      'text-xs px-2 py-0.5 rounded-full border',
      tone === 'cyan' ? 'text-accent-cyan bg-cyan-500/10 border-cyan-500/30' : 'text-muted bg-bg-hover border-bg-border',
    )}>
      {text}
    </span>
  )
}
