import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { LayoutDashboard, Terminal, Settings, HardDrive, Container, LogOut, Network, ShieldCheck, LocateFixed, PhoneCall, Wifi } from 'lucide-react'
import { useAuth } from '@/store/auth'
import { cn } from '@/lib/utils'

const nav = [
  { to: '/', label: '仪表盘', icon: LayoutDashboard, end: true },
  { to: '/interfaces', label: '接口', icon: Network, end: false },
	{ to: '/wifi', label: 'WiFi 热点', icon: Wifi, end: false },
  { to: '/proxy', label: '透明代理', icon: ShieldCheck, end: false },
  { to: '/location', label: 'Apple 定位', icon: LocateFixed, end: false },
  { to: '/wificalling', label: 'Wi-Fi Calling', icon: PhoneCall, end: false },
  { to: '/terminal', label: '终端', icon: Terminal, end: false },
  { to: '/files', label: '文件', icon: HardDrive, end: false },
  { to: '/docker', label: 'Docker', icon: Container, end: false },
  { to: '/system', label: '系统', icon: Settings, end: false },
]

export default function Layout() {
  const { logout, username } = useAuth()
  const navigate = useNavigate()

  const handleLogout = () => {
    logout()
    navigate('/login')
  }

  return (
    <div className="flex h-full">
      {/* 侧栏 */}
      <aside className="w-56 shrink-0 bg-bg-card/60 backdrop-blur border-r border-bg-border flex flex-col">
        <div className="h-16 flex items-center gap-2 px-5 border-b border-bg-border">
          <div className="w-7 h-7 rounded-md bg-gradient-accent shadow-glow flex items-center justify-center">
            <div className="w-2 h-4 bg-white/90 rounded-sm" />
          </div>
          <span className="font-semibold text-gray-100 tracking-wide">Router Panel</span>
        </div>
        <nav className="flex-1 py-3 space-y-0.5 px-2">
          {nav.map((n) => (
            <NavLink
              key={n.to}
              to={n.to}
              end={n.end}
              className={({ isActive }) =>
                cn(
                  'flex items-center gap-3 px-3 py-2 rounded-lg text-sm transition-all',
                  isActive
                    ? 'bg-bg-hover text-accent-cyan shadow-glow-cyan/20'
                    : 'text-gray-400 hover:text-gray-200 hover:bg-bg-hover/60',
                )
              }
              >
                <n.icon size={16} />
                <span className="flex-1">{n.label}</span>
              </NavLink>
          ))}
        </nav>
        <div className="p-3 border-t border-bg-border">
          <div className="px-3 py-1.5 text-xs text-muted">
            当前用户
            <div className="text-sm text-gray-200 font-mono">{username ?? 'admin'}</div>
          </div>
          <button onClick={handleLogout} className="btn-ghost w-full mt-1">
            <LogOut size={15} /> 退出
          </button>
        </div>
      </aside>

      {/* 主区 */}
      <main className="flex-1 overflow-auto">
        <Outlet />
      </main>
    </div>
  )
}
