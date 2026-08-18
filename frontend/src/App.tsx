import { Routes, Route, Navigate } from 'react-router-dom'
import Layout from '@/components/layout/Layout'
import Login from '@/pages/Login'
import Dashboard from '@/pages/Dashboard'
import Terminal from '@/pages/Terminal'
import System from '@/pages/System'
import Files from '@/pages/Files'
import WifiPage from '@/pages/Wifi'
import ModemPage from '@/pages/Modem'
import SMS from '@/pages/SMS'
import CallsPage from '@/pages/Calls'
import InterfacesPage from '@/pages/Interfaces'
import ProxyPage from '@/pages/Proxy'
import LocationPage from '@/pages/Location'
import WifiCallingPage from '@/pages/WifiCalling'
import Placeholder from '@/pages/Placeholder'
import { Container } from 'lucide-react'

function PrivateRoute({ children }: { children: React.ReactNode }) {
  const token = localStorage.getItem('baton_token')
  if (!token) return <Navigate to="/login" replace />
  return <>{children}</>
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route
        path="/"
        element={
          <PrivateRoute>
            <Layout />
          </PrivateRoute>
        }
      >
        <Route index element={<Dashboard />} />
        <Route path="modem" element={<ModemPage />} />
        <Route path="sms" element={<SMS />} />
        <Route path="calls" element={<CallsPage />} />
        <Route path="interfaces" element={<InterfacesPage />} />
        <Route path="wifi" element={<WifiPage />} />
        <Route path="proxy" element={<ProxyPage />} />
        <Route path="location" element={<LocationPage />} />
        <Route path="wificalling" element={<WifiCallingPage />} />
        <Route path="terminal" element={<Terminal />} />
        <Route path="files" element={<Files />} />
        <Route path="docker" element={<Placeholder title="Docker" subtitle="容器管理" icon={<Container size={18} />} />} />
        <Route path="system" element={<System />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}
