import http from './client'

export interface ProxyNode {
  tag: string
  name: string
  type: string
  selected: boolean
  subscription_id?: string
  subscription_name?: string
}

export interface ProxyStatus {
  selector: string
  selected: string
  enabled: boolean
  nodes: ProxyNode[]
}

export interface DirectClient {
  ip: string
}

export interface ProxySubscription {
  id: string
  name: string
  url: string
  node_count: number
  ignored_count: number
  updated_at: string
}

export async function getProxyStatus(): Promise<ProxyStatus> {
  const { data } = await http.get<ProxyStatus>('/proxy/status')
  return data
}

export async function selectProxy(node: string): Promise<ProxyStatus> {
	const { data } = await http.post<ProxyStatus>('/proxy/select', { node })
	return data
}

export async function setProxyEnabled(enabled: boolean): Promise<ProxyStatus> {
  const { data } = await http.post<ProxyStatus>('/proxy/toggle', { enabled })
  return data
}

export async function getProxyNodes(): Promise<ProxyNode[]> {
  const { data } = await http.get<{ nodes: ProxyNode[] }>('/proxy/nodes')
  return data.nodes
}

export async function addProxyNode(uri: string): Promise<ProxyNode> {
  const { data } = await http.post<ProxyNode>('/proxy/nodes', { uri })
  return data
}

export async function deleteProxyNode(node: string): Promise<void> {
  await http.delete(`/proxy/nodes/${encodeURIComponent(node)}`)
}

export async function getProxySubscriptions(): Promise<ProxySubscription[]> {
  const { data } = await http.get<{ subscriptions: ProxySubscription[] }>('/proxy/subscriptions')
  return data.subscriptions ?? []
}

export async function addProxySubscription(name: string, url: string): Promise<ProxySubscription> {
  const { data } = await http.post<ProxySubscription>('/proxy/subscriptions', { name, url })
  return data
}

export async function refreshProxySubscription(id: string): Promise<ProxySubscription> {
  const { data } = await http.post<ProxySubscription>(`/proxy/subscriptions/${encodeURIComponent(id)}/refresh`)
  return data
}

export async function deleteProxySubscription(id: string): Promise<void> {
  await http.delete(`/proxy/subscriptions/${encodeURIComponent(id)}`)
}

export async function getDirectClients(): Promise<DirectClient[]> {
  const { data } = await http.get<{ clients: DirectClient[] }>('/proxy/direct-clients')
  return data.clients ?? []
}

export async function addDirectClient(ip: string): Promise<DirectClient> {
  const { data } = await http.post<DirectClient>('/proxy/direct-clients', { ip })
  return data
}

export async function deleteDirectClient(ip: string): Promise<void> {
  await http.delete(`/proxy/direct-clients/${encodeURIComponent(ip)}`)
}
