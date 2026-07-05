import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'

// 后端嵌入前端时用相对路径，避免路由前缀问题
export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: { '@': path.resolve(__dirname, './src') },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
    chunkSizeWarningLimit: 1500,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://localhost:8080',
    },
  },
})
