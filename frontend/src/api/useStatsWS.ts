import { useEffect, useRef, useState, useCallback } from 'react'
import type { Stats } from '@/api/types'

// 仪表盘 WebSocket：每 5 秒接收一次系统快照，保留最近 60 个点（约 5 分钟）。
const MAX_POINTS = 60

export function useStatsWS() {
  const [stats, setStats] = useState<Stats | null>(null)
  const [history, setHistory] = useState<Stats[]>([])
  const [connected, setConnected] = useState(false)
  const wsRef = useRef<WebSocket | null>(null)
  const reconnectTimer = useRef<number | null>(null)

  const connect = useCallback(() => {
    const token = localStorage.getItem('baton_token')
    if (!token) return
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${location.host}/api/ws/dashboard?token=${token}`)
    wsRef.current = ws

    ws.onopen = () => setConnected(true)
    ws.onclose = () => {
      setConnected(false)
      reconnectTimer.current = window.setTimeout(connect, 3000)
    }
    ws.onerror = () => ws.close()
    ws.onmessage = (ev) => {
      try {
        const s: Stats = JSON.parse(ev.data)
        setStats(s)
        setHistory((h) => {
          const next = [...h, s]
          if (next.length > MAX_POINTS) next.shift()
          return next
        })
      } catch {
        /* ignore */
      }
    }
  }, [])

  useEffect(() => {
    connect()
    return () => {
      if (reconnectTimer.current) clearTimeout(reconnectTimer.current)
      wsRef.current?.close()
    }
  }, [connect])

  return { stats, history, connected }
}
