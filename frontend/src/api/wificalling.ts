import http from './client'

export type WiFiCallingState = 'negotiating' | 'nat_t_seen' | 'tunnel_active' | 'registered'

export interface WiFiCallingDevice {
  ip: string
  endpoint: string
  epdg_host?: string
  epdg_address?: string
  proxy_node?: string
  state: WiFiCallingState
  ike_seen: boolean
  nat_t_seen: boolean
  assured: boolean
  bytes_sent: number
  bytes_received: number
  delta_sent: number
  delta_received: number
  last_activity: string
}

export interface WiFiCallingEvent {
  at: string
  ip: string
  endpoint: string
  epdg_host?: string
  epdg_address?: string
  proxy_node?: string
  state: WiFiCallingState | 'ended'
  kind: 'observed' | 'detected' | 'state_changed' | 'activity' | 'ended'
  activity?: 'observed' | 'handshake_started' | 'handshake_succeeded' | 'handshake_failed' | 'sustained_traffic' | 'session_ended' | 'state_changed'
  bytes_sent?: number
  bytes_received?: number
  duration_seconds?: number
}

export interface WiFiCallingHealth {
  mihomo_api_reachable: boolean
  active_epdg_hosts: number
  attribution: 'matched' | 'ambiguous' | 'no_active_epdg'
}

export interface WiFiCallingStatus {
  devices: WiFiCallingDevice[]
  health: WiFiCallingHealth
}

export async function getWiFiCalling(): Promise<WiFiCallingStatus> {
  const { data } = await http.get<WiFiCallingStatus>('/wificalling')
  return { devices: data.devices ?? [], health: data.health ?? { mihomo_api_reachable: false, active_epdg_hosts: 0, attribution: 'no_active_epdg' } }
}

export async function getWiFiCallingEvents(): Promise<WiFiCallingEvent[]> {
  const { data } = await http.get<{ events: WiFiCallingEvent[] }>('/wificalling/events')
  return data.events ?? []
}

export async function clearWiFiCallingEvents(): Promise<number> {
  const { data } = await http.post<{ removed: number }>('/wificalling/events/clear')
  return data.removed
}
