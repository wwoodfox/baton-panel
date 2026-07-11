import http from './client'

export interface Modem {
  index: number
  path: string
  deviceId: string
  manufacturer: string
  model: string
  revision: string
  hwRevision: string
  imei: string
  equipmentId: string
  state: string
  powerState: string
  lock: string
  signal: Signal
  operatorId: string
  operator: string
  registration: string
  packetService: string
  accessTech: string
  band: string
  apn: string
  ipType: string
  ip: string
  gateway: string
  dns: string[]
  ipv6: string
  uptime: number
  rxBytes: number
  txBytes: number
  primaryPort: string
  simPath: string
  bearerPath: string
}

export interface Signal {
  quality: number
  csq: number
  rsrp: number
  rsrq: number
  sinr: number
  snr: number
}

export async function getStatus(): Promise<{ modem: Modem | null; error?: string }> {
  const { data } = await http.get<{ modem: Modem | null; error?: string }>('/modem/status')
  return data
}

export async function connect(apn: string) {
  await http.post('/modem/connect', { apn })
}

export async function disconnect() {
  await http.post('/modem/disconnect')
}

export async function enable() {
  await http.post('/modem/enable')
}

export async function disable() {
  await http.post('/modem/disable')
}

// ---- SMS ----
export interface SMSMessage {
  id: string
  index: number
  path: string
  number: string
  text: string
  timestamp: string
  state: string
  smsc: string
  storage: string
}

export async function listSMS(): Promise<SMSMessage[]> {
  const { data } = await http.get<{ messages: SMSMessage[]; error?: string }>('/modem/sms')
  return data.messages ?? []
}

export async function deleteSMS(message: Pick<SMSMessage, 'id' | 'index' | 'storage'>) {
  await http.post('/modem/sms/delete', { id: message.id, index: message.index, storage: message.storage })
}

export async function deleteAllSMS() {
  const { data } = await http.post<{ ok: boolean; deleted: number }>('/modem/sms/delete-all')
  return data
}

export async function initSMS() {
  const { data } = await http.post<{ ok: boolean; result: string; error?: string }>('/modem/sms/init')
  return data
}

// ---- Calls ----
export interface CallRecord {
  index: number
  path: string
  number: string
  direction: 'incoming' | 'outgoing' | 'unknown'
  state: string
  stateReason: string
  startedAt: string
  updatedAt: string
  endedAt: string
  active: boolean
  missed: boolean
}

export async function listCalls(): Promise<CallRecord[]> {
  const { data } = await http.get<{ calls: CallRecord[]; error?: string }>('/modem/calls')
  return data.calls ?? []
}

export async function clearCallHistory() {
  const { data } = await http.post<{ ok: boolean; cleared: number }>('/modem/calls/clear')
  return data
}
