/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

declare const process: { env: Record<string, string | undefined> }

// API_TARGET permite apontar para um nobred de dev (ex.: 127.0.0.1:7422).
// TEAM=1 aponta o /api para o nobre-team (7430) em vez do nobred local.
const API_TARGET = process.env.API_TARGET || (process.env.TEAM === '1' ? 'http://127.0.0.1:7430' : 'http://127.0.0.1:7420')

const DEV_ORIGINS = new Set(['http://localhost:5173', 'http://127.0.0.1:5173'])

// Em desenvolvimento o /api vai para o nobred; changeOrigin reescreve o Host
// para 127.0.0.1:7420, que é o único que o daemon aceita.
export default defineConfig({
  plugins: [react()],
  // Build multipágina: index.html (Cockpit local) e team.html (web do time).
  build: {
    rollupOptions: {
      input: {
        main: 'index.html',
        team: 'team.html',
      },
    },
  },
  server: {
    // DEV_ORIGINS fixa a porta 5173: sem strictPort o Vite pularia para 5174 e o
    // WebSocket dos terminais seria recusado.
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': {
        target: API_TARGET,
        changeOrigin: true,
        ws: true,
        // O daemon confere o Origin do WebSocket; só em dev reescrevemos o do
        // Vite, e só para pedidos vindos da própria página do Vite. Qualquer
        // outra origem (outro site aberto no navegador) tem o socket destruído.
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        configure: (proxy: any) => {
          proxy.on('proxyReqWs', (
            proxyReq: { setHeader(k: string, v: string): void; destroy(): void },
            req: { headers: Record<string, string | string[] | undefined> },
            socket: { destroy(): void },
          ) => {
            if (!DEV_ORIGINS.has(String(req.headers.origin ?? ''))) {
              socket.destroy()
              proxyReq.destroy()
              return
            }
            proxyReq.setHeader('Origin', API_TARGET)
          })
        },
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test-setup.ts'],
    globals: true,
  },
})
