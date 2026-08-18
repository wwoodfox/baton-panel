import { useEffect, useState, useRef, useCallback } from 'react'
import { HardDrive, Folder, File as FileIcon, Upload, Download, Trash2, Pencil, FolderPlus, ArrowLeft, Home, FileText, Send, Copy, Check } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { listFiles, getUsage, mkdir, remove, rename, uploadFile, downloadUrl, listTextMessages, createTextMessage, deleteTextMessage, type FileEntry, type DiskUsage, type TextMessage } from '@/api/files'
import { fmtBytes, fmtTime, cn } from '@/lib/utils'

export default function Files() {
  const [path, setPath] = useState('') // 相对 root 的路径
  const [entries, setEntries] = useState<FileEntry[]>([])
  const [usage, setUsage] = useState<DiskUsage | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [uploading, setUploading] = useState<{ name: string; pct: number } | null>(null)
  const [textMessages, setTextMessages] = useState<TextMessage[]>([])
  const [textDraft, setTextDraft] = useState('')
  const [textSaving, setTextSaving] = useState(false)
  const [copiedTextID, setCopiedTextID] = useState<string | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [renameVal, setRenameVal] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [es, u, texts] = await Promise.all([listFiles(path), getUsage(), listTextMessages()])
      setEntries(es)
      setUsage(u)
      setTextMessages(texts)
    } catch (e: any) {
      setError(e.response?.data?.error ?? '加载失败')
    } finally {
      setLoading(false)
    }
  }, [path])

  useEffect(() => { refresh() }, [refresh])

  // 路径面包屑
  const crumbs = path ? path.split('/').filter(Boolean) : []

  const handleOpen = (e: FileEntry) => {
    if (e.isDir) {
      setPath(e.path)
      setSelected(null)
    }
  }

  const handleBack = () => {
    if (!path) return
    const parts = path.split('/').filter(Boolean)
    parts.pop()
    setPath(parts.join('/'))
  }

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files
    if (!files || !files.length) return
    setUploading({ name: files[0].name, pct: 0 })
    try {
      for (const f of Array.from(files)) {
        await uploadFile(path, f, (pct) => setUploading({ name: f.name, pct }))
      }
      setMsg({ ok: true, text: '上传完成' })
      refresh()
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '上传失败' })
    } finally {
      setUploading(null)
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const handleTextUpload = async () => {
    const content = textDraft.trim()
    if (!content) {
      setMsg({ ok: false, text: '请输入要共享的文字' })
      return
    }
    setTextSaving(true)
    try {
      const created = await createTextMessage(content)
      setTextMessages((items) => [created, ...items])
      setTextDraft('')
      setMsg({ ok: true, text: '文字已发布' })
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '发布失败' })
    } finally {
      setTextSaving(false)
    }
  }

  const handleTextDelete = async (m: TextMessage) => {
    if (!confirm('确认删除这条文字消息？')) return
    try {
      await deleteTextMessage(m.id)
      setTextMessages((items) => items.filter((item) => item.id !== m.id))
      setMsg({ ok: true, text: '文字已删除' })
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '删除失败' })
    }
  }

  const handleTextCopy = async (m: TextMessage) => {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(m.content)
      } else {
        const textarea = document.createElement('textarea')
        textarea.value = m.content
        textarea.style.position = 'fixed'
        textarea.style.opacity = '0'
        document.body.appendChild(textarea)
        textarea.select()
        const copied = document.execCommand('copy')
        textarea.remove()
        if (!copied) throw new Error('copy failed')
      }
      setCopiedTextID(m.id)
      setMsg({ ok: true, text: '已复制到剪贴板' })
      window.setTimeout(() => setCopiedTextID((id) => id === m.id ? null : id), 2000)
    } catch {
      setMsg({ ok: false, text: '复制失败，请检查浏览器权限' })
    }
  }

  const handleDownload = (e: FileEntry) => {
    // 用 a 标签触发下载（带 token query）
    const a = document.createElement('a')
    a.href = downloadUrl(e.path)
    a.download = e.name
    document.body.appendChild(a)
    a.click()
    a.remove()
  }

  const handleDelete = async (e: FileEntry) => {
    if (!confirm(`确认删除 ${e.name}？${e.isDir ? '目录下所有内容都会被删除。' : ''}`)) return
    try {
      await remove(e.path)
      setSelected(null)
      setMsg({ ok: true, text: '已删除' })
      refresh()
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '删除失败' })
    }
  }

  const handleMkdir = async () => {
    const name = prompt('新目录名')
    if (!name) return
    try {
      await mkdir(path ? `${path}/${name}` : name)
      setMsg({ ok: true, text: '已创建' })
      refresh()
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '创建失败' })
    }
  }

  const startRename = (e: FileEntry) => {
    setRenaming(e.path)
    setRenameVal(e.name)
  }

  const submitRename = async () => {
    if (!renaming || !renameVal) { setRenaming(null); return }
    const base = renaming.split('/').slice(0, -1).join('/')
    const newPath = base ? `${base}/${renameVal}` : renameVal
    try {
      await rename(renaming, newPath)
      setRenaming(null)
      setMsg({ ok: true, text: '已重命名' })
      refresh()
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '重命名失败' })
    }
  }

  return (
    <>
      <PageHeader
        title="文件管理"
        subtitle={usage ? `${fmtBytes(usage.used)} / ${fmtBytes(usage.total)} (${usage.usedPercent.toFixed(1)}%)` : ''}
        icon={<HardDrive size={18} />}
        actions={
          <>
            <input ref={fileInputRef} type="file" multiple className="hidden" onChange={handleUpload} />
            <button className="btn-ghost" onClick={() => fileInputRef.current?.click()} disabled={!!uploading}>
              <Upload size={15} /> {uploading ? `${uploading.name} ${uploading.pct}%` : '上传'}
            </button>
            <button className="btn-ghost" onClick={handleMkdir}>
              <FolderPlus size={15} /> 新建目录
            </button>
            <button className="btn-ghost" onClick={refresh}>
              刷新
            </button>
          </>
        }
      />
      <Page>
        {error && <div className="text-sm text-red-400">{error}</div>}
        {msg && (
          <div className={cn('text-sm rounded-lg px-3 py-2', msg.ok ? 'text-green-400 bg-green-500/10 border border-green-500/30' : 'text-red-400 bg-red-500/10 border border-red-500/30')}>
            {msg.text}
          </div>
        )}

        <Card>
          <div className="flex items-center justify-between gap-3 mb-3">
            <div className="flex items-center gap-2">
              <FileText size={16} className="text-accent-cyan" />
              <h3 className="text-sm font-medium text-gray-200">共享文字</h3>
              <span className="text-xs text-muted">{textMessages.length} 条</span>
            </div>
          </div>
          <div className="flex flex-col md:flex-row gap-2">
            <textarea
              value={textDraft}
              onChange={(ev) => setTextDraft(ev.target.value)}
              className="input min-h-24 resize-y"
              maxLength={20 * 1024}
              placeholder="输入要在局域网内共享的文字"
            />
            <button className="btn-primary md:self-start shrink-0" onClick={handleTextUpload} disabled={textSaving}>
              <Send size={15} /> {textSaving ? '发布中' : '发布'}
            </button>
          </div>
          <div className="mt-4 space-y-2">
            {textMessages.length === 0 && (
              <div className="text-xs text-muted">暂无共享文字</div>
            )}
            {textMessages.map((m) => (
              <div key={m.id} className="rounded-lg border border-bg-border bg-bg-base/40 px-3 py-2">
                <div className="flex items-start gap-3">
                  <p className="text-sm text-gray-200 whitespace-pre-wrap break-words flex-1">{m.content}</p>
                  <button
                    type="button"
                    onClick={() => handleTextCopy(m)}
                    className="text-muted hover:text-accent-cyan p-1 shrink-0"
                    aria-label="复制文字"
                    title="复制文字"
                  >
                    {copiedTextID === m.id ? <Check size={14} className="text-green-400" /> : <Copy size={14} />}
                  </button>
                  <button
                    type="button"
                    onClick={() => handleTextDelete(m)}
                    className="text-muted hover:text-red-400 p-1 shrink-0"
                    aria-label="删除文字"
                    title="删除文字"
                  >
                    <Trash2 size={14} />
                  </button>
                </div>
                <div className="mt-2 text-xs text-muted font-mono">
                  {fmtTime(new Date(m.createdAt).getTime() / 1000)}
                </div>
              </div>
            ))}
          </div>
        </Card>

        <Card className="p-0 overflow-hidden">
          {/* 面包屑 */}
          <div className="flex items-center gap-2 px-4 py-2.5 border-b border-bg-border text-sm">
            <button onClick={() => setPath('')} className="text-muted hover:text-accent-cyan flex items-center gap-1">
              <Home size={14} /> root
            </button>
            {crumbs.map((c, i) => (
              <span key={i} className="flex items-center gap-2">
                <span className="text-muted">/</span>
                <button
                  onClick={() => setPath(crumbs.slice(0, i + 1).join('/'))}
                  className="text-muted hover:text-accent-cyan"
                >
                  {c}
                </button>
              </span>
            ))}
            {path && (
              <button onClick={handleBack} className="ml-auto text-muted hover:text-gray-200 flex items-center gap-1">
                <ArrowLeft size={14} /> 上级
              </button>
            )}
          </div>

          {/* 文件列表 */}
          <div className="divide-y divide-bg-border">
            {loading && <div className="px-4 py-6 text-center text-muted text-sm">加载中…</div>}
            {!loading && entries.length === 0 && (
              <div className="px-4 py-10 text-center text-muted text-sm">空目录</div>
            )}
            {entries.map((e) => (
              <div
                key={e.path}
                onClick={() => setSelected(e.path === selected ? null : e.path)}
                onDoubleClick={() => handleOpen(e)}
                className={cn(
                  'flex items-center gap-3 px-4 py-2.5 cursor-pointer transition',
                  selected === e.path ? 'bg-bg-hover' : 'hover:bg-bg-hover/50',
                )}
              >
                <span className={e.isDir ? 'text-accent-blue' : 'text-gray-500'}>
                  {e.isDir ? <Folder size={16} /> : <FileIcon size={16} />}
                </span>
                {renaming === e.path ? (
                  <input
                    autoFocus
                    value={renameVal}
                    onChange={(ev) => setRenameVal(ev.target.value)}
                    onBlur={submitRename}
                    onKeyDown={(ev) => { if (ev.key === 'Enter') submitRename(); if (ev.key === 'Escape') setRenaming(null) }}
                    onClick={(ev) => ev.stopPropagation()}
                    className="input py-0.5 px-2 text-sm flex-1 max-w-xs"
                  />
                ) : (
                  <span className="text-sm text-gray-200 flex-1 truncate">{e.name}</span>
                )}
                <span className="text-xs text-muted font-mono w-20 text-right">
                  {e.isDir ? '-' : fmtBytes(e.size)}
                </span>
                <span className="text-xs text-muted font-mono w-28 text-right hidden sm:block">
                  {fmtTime(new Date(e.modTime).getTime() / 1000)}
                </span>
                <div className="flex items-center gap-1 w-16 justify-end">
                  {!e.isDir && (
                    <button
                      onClick={(ev) => { ev.stopPropagation(); handleDownload(e) }}
                      className="text-muted hover:text-accent-cyan p-1"
                      title="下载"
                    >
                      <Download size={14} />
                    </button>
                  )}
                  <button
                    onClick={(ev) => { ev.stopPropagation(); startRename(e) }}
                    className="text-muted hover:text-accent-cyan p-1"
                    title="重命名"
                  >
                    <Pencil size={14} />
                  </button>
                  <button
                    onClick={(ev) => { ev.stopPropagation(); handleDelete(e) }}
                    className="text-muted hover:text-red-400 p-1"
                    title="删除"
                  >
                    <Trash2 size={14} />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </Card>
      </Page>
    </>
  )
}
