import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth } from '@/store/auth'

export default function Login() {
  const { login } = useAuth()
  const navigate = useNavigate()
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await login(username, password)
      // 首次登录强制改密 → 跳系统页
      navigate(res.must_change ? '/system?force_change=1' : '/')
    } catch (err: any) {
      setError(err.response?.data?.error ?? '登录失败')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="min-h-full flex items-center justify-center px-4 relative overflow-hidden">
      {/* 背景装饰 */}
      <div className="absolute inset-0 pointer-events-none">
        <div className="absolute -top-40 -left-40 w-96 h-96 rounded-full bg-accent-blue/10 blur-3xl" />
        <div className="absolute -bottom-40 -right-40 w-96 h-96 rounded-full bg-accent-cyan/10 blur-3xl" />
      </div>

      <div className="card w-full max-w-sm p-8 relative">
        <div className="flex flex-col items-center mb-8">
          <div className="w-12 h-12 rounded-xl bg-gradient-accent shadow-glow flex items-center justify-center mb-3">
            <div className="w-3 h-7 bg-white/90 rounded-sm" />
          </div>
          <h1 className="text-xl font-semibold text-gray-100">Baton Panel</h1>
          <p className="text-xs text-muted mt-1">本腾 U4 管理面板</p>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="label">用户名</label>
            <input
              className="input font-mono"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              autoComplete="username"
            />
          </div>
          <div>
            <label className="label">密码</label>
            <input
              type="password"
              className="input font-mono"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="current-password"
              autoFocus
            />
          </div>
          {error && (
            <div className="text-sm text-red-400 bg-red-500/10 border border-red-500/30 rounded-lg px-3 py-2">
              {error}
            </div>
          )}
          <button type="submit" className="btn-primary w-full" disabled={loading}>
            {loading ? '登录中…' : '登 录'}
          </button>
          <p className="text-xs text-muted text-center pt-1">
            默认账号 <span className="font-mono text-gray-400">admin / admin</span>
          </p>
        </form>
      </div>
    </div>
  )
}
