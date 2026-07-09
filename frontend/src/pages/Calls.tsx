import { useCallback, useEffect, useMemo, useState } from 'react'
import { PhoneCall, PhoneIncoming, PhoneMissed, RefreshCw, Trash2 } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { clearCallHistory, listCalls, type CallRecord } from '@/api/modem'
import { cn } from '@/lib/utils'

export default function CallsPage() {
  const [calls, setCalls] = useState<CallRecord[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const refresh = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      setCalls(await listCalls())
    } catch (e: any) {
      setError(e.response?.data?.error ?? '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    const t = setInterval(refresh, 5000)
    return () => clearInterval(t)
  }, [refresh])

  const activeCalls = useMemo(() => calls.filter((c) => c.active), [calls])
  const missedCalls = useMemo(() => calls.filter((c) => c.missed), [calls])

  const handleClear = async () => {
    if (!confirm('确认清除已结束的通话记录？正在进行的来电会保留。')) return
    setBusy(true)
    try {
      await clearCallHistory()
      await refresh()
    } catch (e: any) {
      setError(e.response?.data?.error ?? '清除失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title="来电"
        subtitle={`${activeCalls.length} 个进行中 / ${missedCalls.length} 个未接`}
        icon={<PhoneIncoming size={18} />}
        actions={
          <>
            <button className="btn-ghost" onClick={refresh} disabled={loading}>
              <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新
            </button>
            {calls.some((c) => !c.active) && (
              <button className="btn-ghost text-red-400 hover:text-red-300" onClick={handleClear} disabled={busy}>
                <Trash2 size={15} /> 清除记录
              </button>
            )}
          </>
        }
      />
      <Page>
        {error && (
          <div className="text-sm rounded-lg px-3 py-2 text-red-400 bg-red-500/10 border border-red-500/30">
            {error}
          </div>
        )}

        {activeCalls.length > 0 && (
          <Card>
            <div className="flex items-center gap-2 mb-4">
              <PhoneIncoming size={16} className="text-green-400" />
              <h3 className="text-sm font-medium text-gray-200">当前来电</h3>
            </div>
            <div className="space-y-3">
              {activeCalls.map((c) => <CallCard key={c.path} call={c} prominent />)}
            </div>
          </Card>
        )}

        <Card>
          <div className="flex items-center gap-2 mb-4">
            <PhoneCall size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">最近通话</h3>
          </div>
          {calls.length === 0 ? (
            <div className="py-12 text-center">
              <PhoneCall size={26} className="text-muted mx-auto mb-3" />
              <p className="text-sm text-gray-300">暂无通话记录</p>
              <p className="text-xs text-muted mt-1">有来电时会自动记录并显示</p>
            </div>
          ) : (
            <div className="space-y-2">
              {calls.map((c) => <CallCard key={`${c.path}-${c.updatedAt}`} call={c} />)}
            </div>
          )}
        </Card>
      </Page>
    </>
  )
}

function CallCard({ call, prominent }: { call: CallRecord; prominent?: boolean }) {
  const incoming = call.direction === 'incoming'
  const title = call.number || '未知号码'
  return (
    <div className={cn(
      'rounded-lg border px-3 py-3',
      prominent ? 'border-green-500/40 bg-green-500/10' : 'border-bg-border bg-bg-base/40',
    )}>
      <div className="flex items-start gap-3">
        <div className={cn(
          'w-9 h-9 rounded-full flex items-center justify-center shrink-0',
          call.missed ? 'bg-red-500/15 text-red-400' : incoming ? 'bg-accent-cyan/20 text-accent-cyan' : 'bg-accent-blue/20 text-accent-blue',
        )}>
          {call.missed ? <PhoneMissed size={16} /> : incoming ? <PhoneIncoming size={16} /> : <PhoneCall size={16} />}
        </div>
        <div className="flex-1 min-w-0">
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <div className="text-sm font-medium text-gray-100 truncate">
                {incoming ? '来电' : call.direction === 'outgoing' ? '去电' : '通话'} {title}
              </div>
              <div className="mt-1 text-xs text-muted">
                {stateLabel(call)} · {fmtCallTime(call.updatedAt || call.startedAt)}
              </div>
            </div>
            <Badge call={call} />
          </div>
        </div>
      </div>
    </div>
  )
}

function Badge({ call }: { call: CallRecord }) {
  const text = call.missed ? '未接' : call.active ? stateLabel(call) : '已结束'
  return (
    <span className={cn(
      'text-xs px-2 py-0.5 rounded-full border shrink-0',
      call.missed
        ? 'text-red-400 bg-red-500/10 border-red-500/30'
        : call.active
          ? 'text-green-400 bg-green-500/10 border-green-500/30'
          : 'text-muted bg-bg-hover border-bg-border',
    )}>
      {text}
    </span>
  )
}

function stateLabel(call: CallRecord): string {
  switch (call.state) {
    case 'ringing-in': return '正在响铃'
    case 'waiting': return '呼叫等待'
    case 'active': return '通话中'
    case 'held': return '保持中'
    case 'dialing': return '拨号中'
    case 'ringing-out': return '等待接听'
    case 'terminated': return '已结束'
    default: return call.state || '-'
  }
}

function fmtCallTime(s: string): string {
  if (!s) return '-'
  const t = new Date(s)
  if (isNaN(t.getTime())) return s
  const now = new Date()
  if (t.toDateString() === now.toDateString()) {
    return t.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
  }
  return `${t.getMonth() + 1}/${t.getDate()} ${t.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })}`
}
