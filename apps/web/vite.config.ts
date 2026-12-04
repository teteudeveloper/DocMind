import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

// Em desenvolvimento o Vite repassa /api e /bff para apps/api.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '../..', '')
  const backend = env.DOCMIND_DEV_BACKEND || 'http://localhost:8080'
  return {
    plugins: [react()],
    server: {
      host: true,
      port: 5173,
      strictPort: true,
      allowedHosts: true,
      proxy: {
        '/api': { target: backend, changeOrigin: true },
        '/bff': { target: backend, changeOrigin: true },
      },
    },
  }
})
