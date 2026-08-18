import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { ArrowLeftRight, CheckCircle2, CircleOff, MonitorSmartphone, Plus, RefreshCw, ShieldCheck, Trash2, X } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import {
  addProxyNode,
  addDirectClient as addProxyDirectClient,
  deleteDirectClient as deleteProxyDirectClient,
  deleteProxyNode,
  getDirectClients,
  getProxyNodes,
  getProxyStatus,
  selectProxy,
  setProxyEnabled,
  type ProxyNode,
  type ProxyStatus,
  type DirectClient,
} from '@/api/proxy'
import { getDevices, type ConnectedDevice } from '@/api/wifi'
import { cn } from '@/lib/utils'

const typeLabels: Record<string, string> = {
  Hysteria2: 'Hysteria2',
  hysteria2: 'Hysteria2',
  AnyTLS: 'AnyTLS',
  anytls: 'AnyTLS',
  VMess: 'VMess',
  Vmess: 'VMess',
  vmess: 'VMess',
  Direct: '直连',
}

export default function ProxyPage() {
  const [status, setStatus] = useState<ProxyStatus | null>(null)
  const [nodes, setNodes] = useState<ProxyNode[]>([])
  const [directClients, setDirectClients] = useState<DirectClient[]>([])
  const [devices, setDevices] = useState<ConnectedDevice[]>([])
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState('')
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)
  const [showAdd, setShowAdd] = useState(false)
  const [showAddClient, setShowAddClient] = useState(false)
  const [nodeURI, setNodeURI] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const [nextStatus, nextNodes, nextDirectClients, nextDevices] = await Promise.all([
        getProxyStatus(),
        getProxyNodes(),
        getDirectClients(),
        getDevices(),
      ])
      setStatus(nextStatus)
      setNodes(nextNodes)
      setDirectClients(nextDirectClients)
      setDevices(nextDevices)
      setMessage(null)
    } catch (error: any) {
      setStatus(null)
      setNodes([])
      setDirectClients([])
      setDevices([])
      setMessage({ ok: false, text: error.response?.data?.error ?? '代理服务不可用' })
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    const timer = setInterval(refresh, 10000)
    return () => clearInterval(timer)
  }, [refresh])

  const select = async (node: ProxyNode) => {
    if (node.selected) return
    const wasEnabled = status?.enabled
    setBusy(node.tag)
    setMessage(null)
    try {
      setStatus(await selectProxy(node.tag))
      setMessage({ ok: true, text: wasEnabled ? `已切换至 ${typeLabels[node.type] ?? node.type}` : `已开启并切换至 ${typeLabels[node.type] ?? node.type}` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '切换失败' })
    } finally {
      setBusy('')
    }
  }

  const addNode = async (event: FormEvent) => {
    event.preventDefault()
    if (!nodeURI.trim()) return
    setBusy('add')
    setMessage(null)
    try {
      const node = await addProxyNode(nodeURI.trim())
      setNodeURI('')
      setShowAdd(false)
      await refresh()
      setMessage({ ok: true, text: `已添加 ${node.tag}` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '添加节点失败' })
    } finally {
      setBusy('')
    }
  }

  const removeNode = async (node: ProxyNode) => {
    const isSelected = status?.enabled && status.selected === node.tag
    if (isSelected) {
      setMessage({ ok: false, text: '正在使用此节点，请先切换到其他节点' })
      return
    }
    if (!confirm(`确认删除代理节点“${node.tag}”？`)) return
    setBusy(`delete:${node.tag}`)
    setMessage(null)
    try {
      await deleteProxyNode(node.tag)
      await refresh()
      setMessage({ ok: true, text: `已删除 ${node.tag}` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '删除节点失败' })
    } finally {
      setBusy('')
    }
  }

  const setClientDirect = async (device: ConnectedDevice) => {
    if (!device.ip) return
    setBusy(`client-add:${device.ip}`)
    setMessage(null)
    try {
      await addProxyDirectClient(device.ip)
      setShowAddClient(false)
      await refresh()
      setMessage({ ok: true, text: `${device.hostname || device.ip} 已设为直连` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '添加直连客户端失败' })
    } finally {
      setBusy('')
    }
  }

  const removeDirectClient = async (client: DirectClient) => {
    if (!confirm(`确认让客户端 ${client.ip} 恢复使用代理？`)) return
    setBusy(`client-delete:${client.ip}`)
    setMessage(null)
    try {
      await deleteProxyDirectClient(client.ip)
      await refresh()
      setMessage({ ok: true, text: `${client.ip} 将恢复使用代理` })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '移除直连客户端失败' })
    } finally {
      setBusy('')
    }
  }

  const toggle = async () => {
    if (!status) return
    const enabled = !status.enabled
    if (!enabled && !confirm('确认关闭透明代理？这会停止代理服务并移除透明路由。')) return
    setBusy('toggle')
    setMessage(null)
    try {
      setStatus(await setProxyEnabled(enabled))
      setMessage({ ok: true, text: enabled ? '透明代理已开启' : '透明代理服务已停止' })
    } catch (error: any) {
      setMessage({ ok: false, text: error.response?.data?.error ?? '设置失败' })
    } finally {
      setBusy('')
    }
  }

  return (
    <>
      <PageHeader
        title="透明代理"
        subtitle="WiFi 客户端流量"
        icon={<ShieldCheck size={18} />}
        actions={
          <button className="btn-ghost" onClick={refresh} disabled={loading || !!busy}>
            <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新
          </button>
        }
      />
      <Page>
        {message && (
          <div className={cn(
            'text-sm rounded-lg px-3 py-2 border',
            message.ok ? 'text-green-400 bg-green-500/10 border-green-500/30' : 'text-red-400 bg-red-500/10 border-red-500/30',
          )}>
            {message.text}
          </div>
        )}

        <Card>
          <div className="flex items-center justify-between gap-4 mb-5">
            <div className="flex items-center gap-2">
              {status?.enabled ? <CheckCircle2 size={16} className="text-green-400" /> : <CircleOff size={16} className="text-muted" />}
              <h3 className="text-sm font-medium text-gray-200">代理状态</h3>
            </div>
            <div className="flex items-center gap-3">
              <span className={cn(
                'text-xs px-2 py-0.5 rounded-full border',
                status?.enabled ? 'text-green-400 bg-green-500/10 border-green-500/30' : 'text-muted bg-bg-hover border-bg-border',
              )}>
                {status ? (status.enabled ? '已开启' : '已关闭') : '不可用'}
              </span>
              <button
                type="button"
                role="switch"
                aria-checked={status?.enabled ?? false}
                aria-label="透明代理开关"
                title={status?.enabled ? '关闭透明代理' : '开启透明代理'}
                onClick={toggle}
                disabled={!status || !!busy}
                className={cn(
                  'relative h-6 w-11 shrink-0 rounded-full p-0.5 transition-colors disabled:cursor-not-allowed disabled:opacity-50',
                  status?.enabled ? 'bg-green-500' : 'bg-bg-hover border border-bg-border',
                )}
              >
                <span className={cn(
                  'block h-5 w-5 rounded-full bg-white shadow-sm transition-transform',
                  status?.enabled ? 'translate-x-5' : 'translate-x-0',
                )} />
              </button>
            </div>
          </div>
          <div className="grid grid-cols-2 gap-y-3 text-sm max-w-lg">
            <div className="text-xs text-muted">选择器</div>
            <div className="font-mono text-gray-200">{status?.selector || '-'}</div>
            <div className="text-xs text-muted">当前节点</div>
            <div className="font-mono text-gray-200">{status ? (status.enabled ? status.selected : 'direct') : '-'}</div>
          </div>
        </Card>

        <Card>
          <div className="flex items-center justify-between gap-3 mb-4">
            <div className="flex items-center gap-2">
              <ArrowLeftRight size={16} className="text-accent-cyan" />
              <h3 className="text-sm font-medium text-gray-200">代理节点</h3>
            </div>
            <button className="btn-ghost" onClick={() => setShowAdd(true)} disabled={!!busy}>
              <Plus size={15} /> 添加节点
            </button>
          </div>
          <div className="divide-y divide-bg-border">
            {!nodes.length && <p className="text-sm text-muted py-4 text-center">暂无代理节点</p>}
            {nodes.filter((node) => node.type !== 'Direct').map((node) => {
              const isSelected = status?.enabled && status.selected === node.tag
              const deleting = busy === `delete:${node.tag}`
              return (
                <div key={node.tag} className="flex items-center gap-3 py-3">
                  <div className={cn(
                    'w-8 h-8 rounded-lg flex items-center justify-center shrink-0',
                    isSelected ? 'bg-green-500/10 text-green-400' : 'bg-bg-hover text-accent-cyan',
                  )}>
                    {isSelected ? <CheckCircle2 size={15} /> : <ShieldCheck size={15} />}
                  </div>
                  <div className="flex-1 min-w-0">
                    <div className="text-sm text-gray-200 font-mono truncate">{node.tag}</div>
                    <div className="text-xs text-muted mt-0.5">{(typeLabels[node.type] ?? node.type) || '未知类型'}</div>
                  </div>
                  {isSelected ? (
                    <span className="text-xs px-2 py-0.5 rounded-full text-green-400 bg-green-500/10 border border-green-500/30 shrink-0">使用中</span>
                  ) : (
                    <button className="btn-ghost shrink-0" onClick={() => select(node)} disabled={!!busy}>
                      {busy === node.tag ? '切换中…' : '切换'}
                    </button>
                  )}
                  <button
                    type="button"
                    className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-muted hover:text-red-400 hover:bg-red-500/10 disabled:cursor-not-allowed disabled:opacity-40"
                    onClick={() => removeNode(node)}
                    disabled={!!busy}
                    aria-label={`删除 ${node.tag}`}
                    title={isSelected ? '请先切换到其他节点' : `删除 ${node.tag}`}
                  >
                    {deleting ? <RefreshCw size={15} className="animate-spin" /> : <Trash2 size={15} />}
                  </button>
                </div>
              )
            })}
          </div>
        </Card>

        <Card>
          <div className="flex items-center justify-between gap-3 mb-4">
            <div className="flex items-center gap-2">
              <MonitorSmartphone size={16} className="text-accent-cyan" />
              <h3 className="text-sm font-medium text-gray-200">不走代理的客户端</h3>
            </div>
            <button className="btn-ghost" onClick={() => setShowAddClient(true)} disabled={!!busy}>
              <Plus size={15} /> 添加客户端
            </button>
          </div>
          <div className="divide-y divide-bg-border">
            {!directClients.length && <p className="text-sm text-muted py-4 text-center">暂无直连客户端</p>}
            {directClients.map((client) => {
              const device = devices.find((item) => item.ip === client.ip)
              const removing = busy === `client-delete:${client.ip}`
              return (
                <div key={client.ip} className="flex items-center gap-3 py-3">
                  <div className="w-8 h-8 rounded-lg flex items-center justify-center shrink-0 bg-bg-hover text-accent-cyan">
                    <MonitorSmartphone size={15} />
                  </div>
                  <div className="flex-1 min-w-0">
                    <div className="text-sm text-gray-200 truncate">{device?.hostname || client.ip}</div>
                    <div className="text-xs text-muted mt-0.5 font-mono truncate">{client.ip}{device?.mac ? ` · ${device.mac}` : ''}</div>
                  </div>
                  <span className="text-xs px-2 py-0.5 rounded-full text-accent-cyan bg-accent-cyan/10 border border-accent-cyan/30 shrink-0">直连</span>
                  <button
                    type="button"
                    className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-muted hover:text-red-400 hover:bg-red-500/10 disabled:cursor-not-allowed disabled:opacity-40"
                    onClick={() => removeDirectClient(client)}
                    disabled={!!busy}
                    aria-label={`移除 ${client.ip} 的直连规则`}
                    title="恢复使用代理"
                  >
                    {removing ? <RefreshCw size={15} className="animate-spin" /> : <Trash2 size={15} />}
                  </button>
                </div>
              )
            })}
          </div>
        </Card>
      </Page>

      {showAdd && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4" role="presentation">
          <form className="w-full max-w-xl rounded-lg border border-bg-border bg-bg-card p-5 shadow-2xl" onSubmit={addNode} role="dialog" aria-modal="true" aria-labelledby="proxy-node-dialog-title">
            <div className="mb-4 flex items-center justify-between gap-3">
              <h2 id="proxy-node-dialog-title" className="text-base font-medium text-gray-100">添加代理节点</h2>
              <button
                type="button"
                className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-muted hover:bg-bg-hover hover:text-gray-100"
                onClick={() => setShowAdd(false)}
                aria-label="关闭"
                title="关闭"
                disabled={busy === 'add'}
              >
                <X size={16} />
              </button>
            </div>
            <label className="label" htmlFor="proxy-uri">代理链接</label>
            <textarea
              id="proxy-uri"
              className="input min-h-32 resize-y font-mono leading-6"
              value={nodeURI}
              onChange={(event) => setNodeURI(event.target.value)}
	              placeholder="vmess://... 或 hysteria2://..."
              autoFocus
              required
              disabled={busy === 'add'}
            />
            <div className="mt-5 flex justify-end gap-2">
              <button type="button" className="btn-ghost" onClick={() => setShowAdd(false)} disabled={busy === 'add'}>取消</button>
              <button type="submit" className="btn-primary" disabled={busy === 'add' || !nodeURI.trim()}>
                {busy === 'add' ? <RefreshCw size={15} className="animate-spin" /> : <Plus size={15} />}
                添加
              </button>
            </div>
          </form>
        </div>
      )}

      {showAddClient && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4" role="presentation">
          <div className="w-full max-w-xl rounded-lg border border-bg-border bg-bg-card p-5 shadow-2xl" role="dialog" aria-modal="true" aria-labelledby="proxy-client-dialog-title">
            <div className="mb-4 flex items-center justify-between gap-3">
              <h2 id="proxy-client-dialog-title" className="text-base font-medium text-gray-100">添加直连客户端</h2>
              <button
                type="button"
                className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-muted hover:bg-bg-hover hover:text-gray-100"
                onClick={() => setShowAddClient(false)}
                aria-label="关闭"
                title="关闭"
                disabled={busy.startsWith('client-add:')}
              >
                <X size={16} />
              </button>
            </div>
            <div className="divide-y divide-bg-border">
              {!devices.filter((device) => device.ip && !directClients.some((client) => client.ip === device.ip)).length && (
                <p className="text-sm text-muted py-4 text-center">暂无可添加客户端</p>
              )}
              {devices.filter((device) => device.ip && !directClients.some((client) => client.ip === device.ip)).map((device) => {
                const adding = busy === `client-add:${device.ip}`
                return (
                  <div key={device.mac} className="flex items-center gap-3 py-3">
                    <div className="w-8 h-8 rounded-lg flex items-center justify-center shrink-0 bg-bg-hover text-accent-cyan">
                      <MonitorSmartphone size={15} />
                    </div>
                    <div className="flex-1 min-w-0">
                      <div className="text-sm text-gray-200 truncate">{device.hostname || device.ip}</div>
                      <div className="text-xs text-muted mt-0.5 font-mono truncate">{device.ip} · {device.mac}</div>
                    </div>
                    <button
                      type="button"
                      className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-accent-cyan hover:bg-accent-cyan/10 disabled:cursor-not-allowed disabled:opacity-40"
                      onClick={() => setClientDirect(device)}
                      disabled={!!busy}
                      aria-label={`让 ${device.hostname || device.ip} 不走代理`}
                      title="设为直连"
                    >
                      {adding ? <RefreshCw size={15} className="animate-spin" /> : <Plus size={16} />}
                    </button>
                  </div>
                )
              })}
            </div>
          </div>
        </div>
      )}
    </>
  )
}
