import http from './client'

export interface LocationSettings {
  enabled: boolean
  name: string
  latitude: number
  longitude: number
  accuracy: number
  random_radius: number
}

export interface LocationStatus extends LocationSettings {
  hotspot_ip: string
  certificate_ok: boolean
  dns_configured: boolean
  listening: boolean
}

export interface LocationEvent {
  at: string
  client_ip: string
  host: string
  target_name: string
  latitude: number
  longitude: number
  locations_patched: number
  result: 'patched' | 'passthrough' | 'disabled' | 'upstream_error' | 'read_error'
  error?: string
}

export async function getLocation(): Promise<LocationStatus> {
  const { data } = await http.get<LocationStatus>('/location')
  return data
}

export async function updateLocation(settings: LocationSettings): Promise<LocationStatus> {
  const { data } = await http.put<LocationStatus>('/location', settings)
  return data
}

export async function setLocationEnabled(enabled: boolean): Promise<LocationStatus> {
  const { data } = await http.post<LocationStatus>('/location/toggle', { enabled })
  return data
}

export async function getLocationEvents(): Promise<LocationEvent[]> {
  const { data } = await http.get<{ events: LocationEvent[] }>('/location/events')
  return data.events
}

export async function clearLocationEvents(): Promise<number> {
  const { data } = await http.post<{ removed: number }>('/location/events/clear')
  return data.removed
}

export function locationCertificateURL(): string {
  const token = localStorage.getItem('baton_token') ?? ''
  return `/api/location/certificate?token=${encodeURIComponent(token)}`
}
