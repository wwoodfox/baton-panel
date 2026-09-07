import http from './client'

export interface Hotspot {
  active: boolean
  ssid: string
  iface: string
  connName: string
  security: string
  channel: number
  ip: string
  mode: string
  manager: 'networkmanager' | 'hostapd' | string
}

export interface ConnectedDevice {
  mac: string
  ip: string
  hostname: string
  connected: string
  rxBytes: number
  txBytes: number
}

export async function getStatus(): Promise<Hotspot> {
  const { data } = await http.get<Hotspot>('/wifi/status')
  return data
}

export async function getDevices(): Promise<ConnectedDevice[]> {
  const { data } = await http.get<{ devices: ConnectedDevice[] }>('/wifi/devices')
  return data.devices ?? []
}

export async function start(ssid: string, password: string) {
  await http.post('/wifi/start', { ssid, password })
}

export async function stop() {
  await http.post('/wifi/stop')
}

export async function restart() {
  await http.post('/wifi/restart')
}

export async function kickDevice(mac: string) {
  await http.post(`/wifi/devices/${encodeURIComponent(mac)}/kick`)
}
