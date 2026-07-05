// 与后端 system.Stats 对应
export interface Stats {
  ts: number
  cpu: { usage: number; cores: number }
  mem: { total: number; used: number; available: number; used_percent: number }
  load: { load1: number; load5: number; load15: number }
  disks: DiskStats[]
  net: NetStats[]
  temps: TempStats[]
  host: HostInfo
  uptime: number
}

export interface DiskStats {
  device: string
  mount: string
  fstype: string
  total: number
  used: number
  free: number
  used_percent: number
}

export interface NetStats {
  name: string
  bytes_sent: number
  bytes_recv: number
  packets_sent: number
  packets_recv: number
}

export interface TempStats {
  sensor: string
  temp: number
}

export interface HostInfo {
  hostname: string
  os: string
  platform: string
  kernel_arch: string
  kernel_version: string
}
