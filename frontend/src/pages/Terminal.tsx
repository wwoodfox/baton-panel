import { useEffect, useRef } from 'react'
import { Terminal as TermIcon } from 'lucide-react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { PageHeader } from '@/components/ui/Card'

export default function TerminalPage() {
  const containerRef = useRef<HTMLDivElement>(null)
  const termRef = useRef<Terminal | null>(null)

  useEffect(() => {
    if (!containerRef.current) return
    const token = localStorage.getItem('baton_token')
    if (!token) return

    const term = new Terminal({
      fontFamily: 'JetBrains Mono, Menlo, monospace',
      fontSize: 13,
      theme: {
        background: '#0a0e1a',
        foreground: '#d1d5db',
        cursor: '#06b6d4',
        selectionBackground: '#1f2a44',
        black: '#0a0e1a',
        red: '#ef4444',
        green: '#22c55e',
        yellow: '#eab308',
        blue: '#3b82f6',
        magenta: '#a855f7',
        cyan: '#06b6d4',
        white: '#e5e7eb',
      },
      cursorBlink: true,
      allowProposedApi: true,
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(containerRef.current)
    fit.fit()
    termRef.current = term
    term.writeln('\x1b[36m▶ 连接终端...\x1b[0m')

    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${location.host}/api/ws/terminal?token=${token}`)

    ws.onopen = () => {
      term.clear()
      ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
    }
    ws.onmessage = (ev) => {
      try {
        const m = JSON.parse(ev.data)
        if (m.type === 'output') term.write(m.data)
        else if (m.type === 'exit') term.writeln('\r\n\x1b[31m[会话结束]\x1b[0m')
      } catch {
        /* ignore */
      }
    }
    ws.onclose = () => term.writeln('\r\n\x1b[31m[连接断开]\x1b[0m')

    const onData = (data: string) => ws.send(JSON.stringify({ type: 'input', data }))
    term.onData(onData)
    term.onResize(({ cols, rows }) => ws.send(JSON.stringify({ type: 'resize', cols, rows })))

    const onResize = () => fit.fit()
    window.addEventListener('resize', onResize)

    return () => {
      window.removeEventListener('resize', onResize)
      ws.close()
      term.dispose()
    }
  }, [])

  return (
    <>
      <PageHeader title="终端" subtitle="Web Shell (bash)" icon={<TermIcon size={18} />} />
      <div className="p-6 h-[calc(100%-65px)]">
        <div className="card p-2 h-full">
          <div ref={containerRef} className="h-full w-full" />
        </div>
      </div>
    </>
  )
}
