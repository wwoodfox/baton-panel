import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Settings, Power, RefreshCw, KeyRound, AlertTriangle } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { useAuth } from '@/store/auth'
import { power } from '@/api/client'

export default function System() {
  const [params] = useSearchParams()
  const forceChange = params.get('force_change') === '1'
  const { mustChange, changePassword } = useAuth()

  const [oldPw, setOldPw] = useState('')
  const [newPw, setNewPw] = useState('')
  const [confirmPw, setConfirmPw] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const handleChangePw = async (e: React.FormEvent) => {
    e.preventDefault()
    setMsg(null)
    if (newPw !== confirmPw) {
      setMsg({ ok: false, text: '两次新密码不一致' })
      return
    }
    setBusy(true)
    try {
      await changePassword(oldPw, newPw)
      setMsg({ ok: true, text: '密码修改成功' })
      setOldPw(''); setNewPw(''); setConfirmPw('')
    } catch (err: any) {
      setMsg({ ok: false, text: err.response?.data?.error ?? '修改失败' })
    } finally {
      setBusy(false)
    }
  }

  const handlePower = async (action: 'reboot' | 'shutdown') => {
    if (!confirm(`确认${action === 'reboot' ? '重启' : '关机'}？`)) return
    try {
      await power(action)
      setMsg({ ok: true, text: `已发送${action === 'reboot' ? '重启' : '关机'}指令` })
    } catch (err: any) {
      setMsg({ ok: false, text: '操作失败' })
    }
  }

  return (
    <>
      <PageHeader title="系统" subtitle="密码与电源管理" icon={<Settings size={18} />} />
      <Page>
        {forceChange && mustChange && (
          <Card className="border-yellow-500/40 bg-yellow-500/5">
            <div className="flex items-start gap-3">
              <AlertTriangle className="text-yellow-400 shrink-0 mt-0.5" size={18} />
              <div className="text-sm">
                <p className="text-yellow-200 font-medium">首次登录请修改默认密码</p>
                <p className="text-yellow-200/60 text-xs mt-1">默认口令 admin 不安全，请立即修改。</p>
              </div>
            </div>
          </Card>
        )}

        <Card>
          <div className="flex items-center gap-2 mb-4">
            <KeyRound size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">修改密码</h3>
          </div>
          <form onSubmit={handleChangePw} className="space-y-4 max-w-sm">
            <div>
              <label className="label">当前密码</label>
              <input type="password" className="input font-mono" value={oldPw} onChange={(e) => setOldPw(e.target.value)} required />
            </div>
            <div>
              <label className="label">新密码（≥6 位）</label>
              <input type="password" className="input font-mono" value={newPw} onChange={(e) => setNewPw(e.target.value)} required />
            </div>
            <div>
              <label className="label">确认新密码</label>
              <input type="password" className="input font-mono" value={confirmPw} onChange={(e) => setConfirmPw(e.target.value)} required />
            </div>
            {msg && (
              <div className={`text-sm rounded-lg px-3 py-2 ${msg.ok ? 'text-green-400 bg-green-500/10 border border-green-500/30' : 'text-red-400 bg-red-500/10 border border-red-500/30'}`}>
                {msg.text}
              </div>
            )}
            <button type="submit" className="btn-primary" disabled={busy}>
              {busy ? '提交中…' : '修改密码'}
            </button>
          </form>
        </Card>

        <Card>
          <div className="flex items-center gap-2 mb-4">
            <Power size={16} className="text-accent-cyan" />
            <h3 className="text-sm font-medium text-gray-200">电源管理</h3>
          </div>
          <div className="flex gap-3">
            <button onClick={() => handlePower('reboot')} className="btn-ghost">
              <RefreshCw size={15} /> 重启
            </button>
            <button onClick={() => handlePower('shutdown')} className="btn-ghost text-red-400 hover:text-red-300">
              <Power size={15} /> 关机
            </button>
          </div>
          <p className="text-xs text-muted mt-3">操作通过 systemctl 执行，需 root 权限。</p>
        </Card>
      </Page>
    </>
  )
}
