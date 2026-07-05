import { create } from 'zustand'
import { login as apiLogin, changePassword as apiChangePw, type LoginResp } from '@/api/client'

interface AuthState {
  username: string | null
  mustChange: boolean
  authed: boolean
  login: (u: string, p: string) => Promise<LoginResp>
  changePassword: (oldPw: string, newPw: string) => Promise<void>
  logout: () => void
}

export const useAuth = create<AuthState>((set) => ({
  username: null,
  mustChange: false,
  authed: !!localStorage.getItem('baton_token'),
  login: async (u, p) => {
    const res = await apiLogin(u, p)
    localStorage.setItem('baton_token', res.token)
    set({ username: res.username, mustChange: res.must_change, authed: true })
    return res
  },
  changePassword: async (oldPw, newPw) => {
    await apiChangePw(oldPw, newPw)
    set({ mustChange: false })
  },
  logout: () => {
    localStorage.removeItem('baton_token')
    set({ username: null, authed: false, mustChange: false })
  },
}))
