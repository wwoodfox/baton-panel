import http from './client'

export interface FileEntry {
  name: string
  path: string
  isDir: boolean
  size: number
  modTime: string
  mode: number
}

export interface DiskUsage {
  total: number
  used: number
  free: number
  usedPercent: number
}

export interface TextMessage {
  id: string
  content: string
  createdAt: string
}

export async function listFiles(path = ''): Promise<FileEntry[]> {
  const { data } = await http.get<{ entries: FileEntry[] }>('/files', { params: { path } })
  return data.entries ?? []
}

export async function getUsage(): Promise<DiskUsage> {
  const { data } = await http.get<DiskUsage>('/files/usage')
  return data
}

export async function mkdir(path: string) {
  await http.post('/files/mkdir', { path })
}

export async function remove(path: string) {
  await http.post('/files/remove', { path })
}

export async function rename(oldPath: string, newPath: string) {
  await http.post('/files/rename', { old: oldPath, new: newPath })
}

export async function uploadFile(targetDir: string, file: File, onProgress?: (pct: number) => void) {
  const form = new FormData()
  form.append('file', file)
  form.append('path', targetDir)
  await http.post('/files/upload', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: (e) => {
      if (onProgress && e.total) onProgress(Math.round((e.loaded / e.total) * 100))
    },
  })
}

export async function listTextMessages(): Promise<TextMessage[]> {
  const { data } = await http.get<{ messages: TextMessage[] }>('/files/text-messages')
  return data.messages ?? []
}

export async function createTextMessage(content: string): Promise<TextMessage> {
  const { data } = await http.post<{ message: TextMessage }>('/files/text-messages', { content })
  return data.message
}

export async function deleteTextMessage(id: string) {
  await http.post('/files/text-messages/remove', { id })
}

// 下载：直接走浏览器，附带 token（用 query，后端 WSAuth 已支持；这里下载走 GET，
// 我们在 client 里加一个带 token 的下载函数）
export function downloadUrl(path: string): string {
  const token = localStorage.getItem('baton_token') ?? ''
  return `/api/files/download?path=${encodeURIComponent(path)}&token=${encodeURIComponent(token)}`
}
