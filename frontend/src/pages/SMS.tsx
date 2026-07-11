import { useEffect, useState, useCallback } from 'react'
import { MessageSquare, Trash2, RefreshCw, Inbox, Zap } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { listSMS, deleteSMS, deleteAllSMS, initSMS, type SMSMessage } from '@/api/modem'
import { cn } from '@/lib/utils'

export default function SMS() {
  const [messages, setMessages] = useState<SMSMessage[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const [selected, setSelected] = useState<string | null>(null)
  const [autoRefresh, setAutoRefresh] = useState(true)

  const refresh = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const list = await listSMS()
      setMessages(list)
    } catch (e: any) {
      setError(e.response?.data?.error ?? '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    if (!autoRefresh) return
    const t = setInterval(refresh, 10000) // 10 秒自动刷新
    return () => clearInterval(t)
  }, [refresh, autoRefresh])

  const messageKey = (m: SMSMessage) => m.id || `${m.index}-${m.timestamp}-${m.number}-${m.text}`

  const handleDelete = async (message: SMSMessage) => {
    if (!confirm('确认删除这条短信？')) return
    const key = messageKey(message)
    setBusy(`del-${key}`)
    try {
      await deleteSMS(message)
      setMessages((m) => m.filter((x) => messageKey(x) !== key))
      setSelected(null)
    } catch (e: any) {
      setError(e.response?.data?.error ?? '删除失败')
    } finally {
      setBusy('')
    }
  }

  const handleDeleteAll = async () => {
    if (!confirm(`确认删除全部 ${messages.length} 条短信？此操作不可撤销。`)) return
    setBusy('all')
    try {
      const res = await deleteAllSMS()
      setMessages([])
      setSelected(null)
      setError(`已删除 ${res.deleted} 条`)
    } catch (e: any) {
      setError(e.response?.data?.error ?? '删除失败')
    } finally {
      setBusy('')
    }
  }

  const handleInit = async () => {
    setBusy('init')
    setError('')
    try {
      const res = await initSMS()
      if (res.ok) {
        setError(`初始化成功：${res.result}`)
        refresh()
      } else {
        setError(res.error ?? '初始化失败')
      }
    } catch (e: any) {
      setError(e.response?.data?.error ?? '初始化失败')
    } finally {
      setBusy('')
    }
  }

  const unreadCount = messages.filter((m) => m.state !== 'sent').length

  return (
    <>
      <PageHeader
        title="短信"
        subtitle={`${messages.length} 条${unreadCount !== messages.length ? ` · ${unreadCount} 条接收` : ''}`}
        icon={<MessageSquare size={18} />}
        actions={
          <>
            <button
              className="btn-primary"
              onClick={handleInit}
              disabled={busy === 'init'}
              title="设置短信存储到设备内存并开启接收"
            >
              <Zap size={15} /> {busy === 'init' ? '初始化中…' : '初始化接收'}
            </button>
            <button
              className={cn('btn-ghost', autoRefresh && 'text-accent-cyan')}
              onClick={() => setAutoRefresh(!autoRefresh)}
              title="自动刷新开关"
            >
              <Inbox size={15} /> {autoRefresh ? '自动' : '手动'}
            </button>
            <button className="btn-ghost" onClick={refresh} disabled={loading}>
              <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新
            </button>
            {messages.length > 0 && (
              <button className="btn-ghost text-red-400 hover:text-red-300" onClick={handleDeleteAll} disabled={!!busy}>
                <Trash2 size={15} /> 全部删除
              </button>
            )}
          </>
        }
      />
      <Page>
        {error && (
          <div className={cn(
            'text-sm rounded-lg px-3 py-2',
            error.startsWith('已删除')
              ? 'text-green-400 bg-green-500/10 border border-green-500/30'
              : 'text-red-400 bg-red-500/10 border border-red-500/30',
          )}>
            {error}
          </div>
        )}

        {messages.length === 0 && !error && (
          <Card className="flex flex-col items-center justify-center py-16 text-center">
            <Inbox className="text-muted mb-3" size={28} />
            <p className="text-sm text-gray-300">收件箱为空</p>
            <p className="text-xs text-muted mt-1">收到短信后将自动显示{autoRefresh ? '（每 10 秒刷新）' : ''}</p>
          </Card>
        )}

        {messages.length > 0 && (
          <div className="space-y-3">
            {messages.map((m) => {
              const isSent = m.state === 'sent'
              const key = messageKey(m)
              return (
                <Card
                  key={key}
                  className={cn(
                    'p-4 cursor-pointer transition',
                    selected === key ? 'border-accent-blue/50' : 'hover:border-bg-hover',
                  )}
                  >
                  <div
                    onClick={() => setSelected(selected === key ? null : key)}
                  >
                    <div className="flex items-start gap-3">
                      <div className={cn(
                        'w-9 h-9 rounded-full flex items-center justify-center shrink-0',
                        isSent ? 'bg-accent-blue/20 text-accent-blue' : 'bg-accent-cyan/20 text-accent-cyan',
                      )}>
                        {isSent ? <MessageSquare size={15} /> : <Inbox size={15} />}
                      </div>
                      <div className="flex-1 min-w-0">
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-sm font-medium text-gray-100 truncate">
                            {isSent ? '发送至' : '来自'} {m.number || '未知号码'}
                          </span>
                          <span className="text-xs text-muted font-mono shrink-0">
                            {fmtSMSTime(m.timestamp)}
                          </span>
                        </div>
                        <p className={cn(
                          'text-sm text-gray-300 mt-1 whitespace-pre-wrap break-words',
                          selected !== key && 'line-clamp-2',
                        )}>
                          {m.text || '(空短信)'}
                        </p>
                        {selected === key && (
                          <div className="flex items-center gap-3 mt-3 pt-3 border-t border-bg-border">
                            <span className="text-xs text-muted">状态: {m.state || '-'}</span>
                            {m.smsc && <span className="text-xs text-muted">SMSC: {m.smsc}</span>}
                            <button
                              onClick={(e) => { e.stopPropagation(); handleDelete(m) }}
                              className="ml-auto text-xs text-red-400 hover:text-red-300 flex items-center gap-1"
                              disabled={busy === `del-${key}`}
                            >
                              <Trash2 size={13} /> {busy === `del-${key}` ? '删除中…' : '删除'}
                            </button>
                          </div>
                        )}
                      </div>
                    </div>
                  </div>
                </Card>
              )
            })}
          </div>
        )}
      </Page>
    </>
  )
}

// fmtSMSTime 格式化短信时间戳。
function fmtSMSTime(s: string): string {
  if (!s) return '-'
  const t = new Date(s)
  if (isNaN(t.getTime())) return s
  // 同一天的只显示时分，否则显示月日时分
  const now = new Date()
  if (t.toDateString() === now.toDateString()) {
    return t.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
  }
  return `${t.getMonth() + 1}/${t.getDate()} ${t.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })}`
}
