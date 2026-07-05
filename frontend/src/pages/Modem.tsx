import { useEffect, useState, useCallback } from 'react'
import { Radio, RefreshCw, Power, WifiOff, Activity, Antenna, Signal as SignalIcon, ArrowDown, ArrowUp, Clock } from 'lucide-react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { getStatus, connect as connectModem, disconnect as disconnectModem, type Modem } from '@/api/modem'
import { cn, fmtBytes } from '@/lib/utils'

// 信号质量 → 信号格数（1-5）
function signalBars(quality: number): number {
  if (quality <= 0) return 0
  return Math.min(5, Math.ceil(quality / 20))
}

// RSRP 评级（dBm）：>-90 优，-90~-100 良，-100~-110 一般，<-110 差
function rsrpLevel(rsrp: number): { label: string; color: string } {
  if (rsrp === 0) return { label: '-', color: 'text-muted' }
  if (rsrp > -90) return { label: '优', color: 'text-green-400' }
  if (rsrp > -100) return { label: '良', color: 'text-accent-cyan' }
  if (rsrp > -110) return { label: '一般', color: 'text-yellow-400' }
  return { label: '差', color: 'text-red-400' }
}

// 秒 → "1天2时3分"
function fmtUptime(sec: number): string {
  if (!sec || sec <= 0) return '-'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const parts: string[] = []
  if (d) parts.push(`${d}天`)
  if (h) parts.push(`${h}时`)
  if (m) parts.push(`${m}分`)
  if (!d && !h) parts.push(`${s}秒`)
  return parts.join('')
}

export default function ModemPage() {
  const [modem, setModem] = useState<Modem | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [apn, setApn] = useState('')
  const [showConnect, setShowConnect] = useState(false)

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const { modem: m, error: e } = await getStatus()
      setModem(m)
      setError(e ?? '')
    } catch (err: any) {
      setError(err.response?.data?.error ?? '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    const t = setInterval(refresh, 5000)
    return () => clearInterval(t)
  }, [refresh])

  const handleConnect = async () => {
    setBusy('connect')
    setMsg(null)
    try {
      await connectModem(apn)
      setMsg({ ok: true, text: '已发起拨号连接' })
      setShowConnect(false)
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '连接失败' })
    } finally {
      setBusy('')
    }
  }

  const handleDisconnect = async () => {
    if (!confirm('确认断开 4G 数据连接？')) return
    setBusy('disconnect')
    try {
      await disconnectModem()
      setMsg({ ok: true, text: '已断开' })
      refresh()
    } catch (e: any) {
      setMsg({ ok: false, text: e.response?.data?.error ?? '断开失败' })
    } finally {
      setBusy('')
    }
  }

  const connected = modem?.state === 'connected'
  const bars = modem ? signalBars(modem.signal.quality) : 0
  const rsrp = modem ? rsrpLevel(modem.signal.rsrp) : rsrpLevel(0)

  return (
    <>
      <PageHeader
        title="4G Modem"
        subtitle="ModemManager 管理"
        icon={<Radio size={18} />}
        actions={
          <button className="btn-ghost" onClick={refresh} disabled={loading}>
            <RefreshCw size={15} className={loading ? 'animate-spin' : ''} /> 刷新
          </button>
        }
      />
      <Page>
        {msg && (
          <div className={cn('text-sm rounded-lg px-3 py-2', msg.ok ? 'text-green-400 bg-green-500/10 border border-green-500/30' : 'text-red-400 bg-red-500/10 border border-red-500/30')}>
            {msg.text}
          </div>
        )}

        {error && !modem && (
          <Card className="flex flex-col items-center justify-center py-12 text-center">
            <WifiOff className="text-muted mb-3" size={28} />
            <p className="text-sm text-gray-300 mb-1">未发现 Modem</p>
            <p className="text-xs text-muted">{error}</p>
            <p className="text-xs text-muted mt-2">请确认 ModemManager 服务运行中，且 modem 已被识别</p>
          </Card>
        )}

        {modem && (
          <>
            {/* 信号大卡 */}
            <Card>
              <div className="flex items-center justify-between mb-5">
                <div className="flex items-center gap-2">
                  <Antenna size={16} className="text-accent-cyan" />
                  <h3 className="text-sm font-medium text-gray-200">信号</h3>
                </div>
                <span className={cn(
                  'text-xs px-2 py-0.5 rounded-full',
                  connected ? 'text-green-400 bg-green-500/10 border border-green-500/30' : 'text-muted bg-bg-hover border border-bg-border',
                )}>
                  {modem.state}
                </span>
              </div>

              <div className="flex items-center gap-6">
                <div className="flex items-end gap-1 h-12">
                  {[1, 2, 3, 4, 5].map((n) => (
                    <div
                      key={n}
                      className={cn(
                        'w-2 rounded-sm transition-all',
                        n <= bars ? 'bg-gradient-accent shadow-glow' : 'bg-bg-hover',
                      )}
                      style={{ height: `${n * 20}%` }}
                    />
                  ))}
                </div>
                <div>
                  <div className="text-3xl font-mono font-semibold text-gray-100">
                    {modem.signal.quality || '-'}<span className="text-base text-muted">%</span>
                  </div>
                  <div className="text-xs text-muted">信号质量</div>
                </div>
                <div className="ml-auto text-right">
                  <div className={cn('text-sm font-medium', rsrp.color)}>{rsrp.label}</div>
                  <div className="text-xs text-muted font-mono">RSRP {modem.signal.rsrp || '-'}</div>
                </div>
              </div>

              <div className="grid grid-cols-2 sm:grid-cols-4 gap-4 mt-5 pt-4 border-t border-bg-border">
                <SignalMetric label="CSQ" value={modem.signal.csq ? `${modem.signal.csq}/31` : '-'} />
                <SignalMetric label="RSRP" value={modem.signal.rsrp ? `${modem.signal.rsrp} dBm` : '-'} />
                <SignalMetric label="RSRQ" value={modem.signal.rsrq ? `${modem.signal.rsrq} dB` : '-'} />
                <SignalMetric label="SNR" value={modem.signal.snr ? `${modem.signal.snr} dB` : '-'} />
              </div>
            </Card>

            {/* 连接状态 */}
            <Card>
              <div className="flex items-center gap-2 mb-4">
                <Activity size={16} className="text-accent-cyan" />
                <h3 className="text-sm font-medium text-gray-200">连接状态</h3>
              </div>
              <div className="grid grid-cols-2 lg:grid-cols-4 gap-4 mb-5">
                <MetricBox icon={<Clock size={14} />} label="连接时长" value={fmtUptime(modem.uptime)} />
                <MetricBox icon={<ArrowDown size={14} />} label="下行流量" value={fmtBytes(modem.rxBytes)} />
                <MetricBox icon={<ArrowUp size={14} />} label="上行流量" value={fmtBytes(modem.txBytes)} />
                <MetricBox icon={<Activity size={14} />} label="APN" value={modem.apn || '-'} mono />
              </div>
              <dl className="grid grid-cols-2 gap-y-3 text-sm pt-4 border-t border-bg-border">
                <InfoRow k="IPv4 地址" v={modem.ip} mono />
                <InfoRow k="IPv4 网关" v={modem.gateway} mono />
                <InfoRow k="DNS" v={modem.dns?.join(', ')} mono />
                <InfoRow k="IP 类型" v={modem.ipType} />
                <InfoRow k="IPv6 地址" v={modem.ipv6} mono />
                <InfoRow k="承载接口" v="wwan0" mono />
              </dl>
            </Card>

            {/* 模组信息 */}
            <Card>
              <div className="flex items-center gap-2 mb-4">
                <Activity size={16} className="text-accent-cyan" />
                <h3 className="text-sm font-medium text-gray-200">模组信息</h3>
              </div>
              <dl className="grid grid-cols-2 gap-y-3 text-sm">
                <InfoRow k="制造商" v={modem.manufacturer} mono />
                <InfoRow k="型号" v={modem.model} mono />
                <InfoRow k="固件版本" v={modem.revision} mono />
                <InfoRow k="硬件版本" v={modem.hwRevision} mono />
                <InfoRow k="IMEI" v={modem.imei} mono />
                <InfoRow k="设备 ID" v={modem.deviceId} mono />
                <InfoRow k="主端口" v={modem.primaryPort} mono />
                <InfoRow k="电源状态" v={modem.powerState} />
                <InfoRow k="运营商" v={modem.operator} />
                <InfoRow k="运营商 ID" v={modem.operatorId} mono />
                <InfoRow k="注册状态" v={modem.registration} />
                <InfoRow k="分组数据" v={modem.packetService} />
                <InfoRow k="接入技术" v={modem.accessTech} />
                <InfoRow k="频段" v={modem.band} />
                <InfoRow k="SIM 卡锁" v={modem.lock} />
              </dl>
            </Card>

            {/* 控制按钮 */}
            <Card>
              <div className="flex items-center gap-2 mb-4">
                <Power size={16} className="text-accent-cyan" />
                <h3 className="text-sm font-medium text-gray-200">连接控制</h3>
              </div>
              <div className="flex gap-2 flex-wrap">
                {connected ? (
                  <button className="btn-ghost text-red-400 hover:text-red-300" onClick={handleDisconnect} disabled={!!busy}>
                    <WifiOff size={15} /> {busy === 'disconnect' ? '断开中…' : '断开连接'}
                  </button>
                ) : (
                  <button className="btn-primary" onClick={() => setShowConnect(!showConnect)} disabled={!!busy}>
                    <SignalIcon size={15} /> {busy === 'connect' ? '连接中…' : '拨号连接'}
                  </button>
                )}
              </div>

              {showConnect && !connected && (
                <div className="mt-4 pt-4 border-t border-bg-border space-y-3">
                  <div>
                    <label className="label">APN（可留空，使用默认）</label>
                    <input className="input" value={apn} onChange={(e) => setApn(e.target.value)} placeholder="如 cmnet / 3gnet / ctnet" />
                  </div>
                  <button className="btn-primary" onClick={handleConnect} disabled={busy === 'connect'}>
                    {busy === 'connect' ? '连接中…' : '确认连接'}
                  </button>
                </div>
              )}
            </Card>
          </>
        )}
      </Page>
    </>
  )
}

function SignalMetric({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <div className="text-xs text-muted mb-0.5">{label}</div>
      <div className="text-sm font-mono text-gray-200">{value}</div>
    </div>
  )
}

function MetricBox({ icon, label, value, mono }: { icon: React.ReactNode; label: string; value: string; mono?: boolean }) {
  return (
    <div className="bg-bg-base/60 rounded-lg p-3 border border-bg-border">
      <div className="flex items-center gap-1.5 text-xs text-muted mb-1">
        <span className="text-accent-cyan">{icon}</span>
        {label}
      </div>
      <div className={cn('text-sm text-gray-100 truncate', mono && 'font-mono')}>{value}</div>
    </div>
  )
}

function InfoRow({ k, v, mono }: { k: string; v: string; mono?: boolean }) {
  return (
    <>
      <dt className="text-xs text-muted">{k}</dt>
      <dd className={cn('text-sm text-gray-200', mono && 'font-mono')}>{v || '-'}</dd>
    </>
  )
}
