import axios from 'axios'

const http = axios.create({
  baseURL: '/api',
  timeout: 10000,
})

// 注入 JWT
http.interceptors.request.use((cfg) => {
  const token = localStorage.getItem('baton_token')
  if (token) cfg.headers.Authorization = `Bearer ${token}`
  return cfg
})

// 401 → 跳登录
http.interceptors.response.use(
  (res) => res,
  (err) => {
    if (err.response?.status === 401) {
      localStorage.removeItem('baton_token')
      if (!window.location.pathname.startsWith('/login')) {
        window.location.href = '/login'
      }
    }
    return Promise.reject(err)
  },
)

export default http

// ---- API 方法 ----
export interface LoginResp {
  token: string
  username: string
  must_change: boolean
}

export async function login(username: string, password: string): Promise<LoginResp> {
  const { data } = await http.post<LoginResp>('/login', { username, password })
  return data
}

export async function changePassword(oldPassword: string, newPassword: string) {
  await http.post('/password', { old_password: oldPassword, new_password: newPassword })
}

export async function power(action: 'reboot' | 'shutdown') {
  await http.post('/power', { action })
}
