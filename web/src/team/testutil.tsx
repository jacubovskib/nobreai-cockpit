import { render } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Action } from './types'

type Out = { status?: number; body?: unknown; text?: string }
// O handler pode devolver uma Promise para segurar a resposta (veja gate).
export type Handler = (init: RequestInit | undefined, url: string) => Out | Promise<Out>

// mockFetch roteia por "MÉTODO url"; devolve o vi.fn para conferir as chamadas.
export function mockFetch(routes: Record<string, Handler | unknown>) {
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const key = `${init?.method ?? 'GET'} ${url}`
    if (!(key in routes)) return new Response(JSON.stringify({ error: `sem rota ${key}` }), { status: 404 })
    const r = routes[key]
    const out = typeof r === 'function' ? await (r as Handler)(init, url) : { body: r }
    // 204/205/304 não podem ter corpo: o Response do Node recusa até string vazia.
    if ([204, 205, 304].includes(out.status ?? 200)) return new Response(null, { status: out.status })
    if (out.text !== undefined) return new Response(out.text, { status: out.status ?? 200 })
    return new Response(JSON.stringify(out.body ?? null), { status: out.status ?? 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

// gate segura uma resposta até release(): serve para testar o que acontece com a requisição pendente.
export function gate() {
  let release!: () => void
  const wait = new Promise<void>((r) => { release = r })
  return { wait, release }
}

export function Probe() {
  const l = useLocation()
  return <div data-testid="loc">{l.pathname + l.search}</div>
}

export function wrap(ui: React.ReactNode, at = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const out = render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[at]}>{ui}<Probe /></MemoryRouter>
    </QueryClientProvider>,
  )
  return { ...out, qc }
}

export const field = (value: string) => ({ value, updated_at: '2026-11-18T10:00:00Z', updated_by: 1, origin: 'web' })
export const CAN_MEMBRO: Action[] = [
  'planejar_sprint', 'editar_sprint', 'iniciar_sprint', 'encerrar_sprint', 'editar_backlog', 'editar_criterios', 'marcar_criterio',
  'estimar', 'pedir_estimativa', 'aceitar', 'devolver', 'reabrir', 'cancelar', 'editar_epico', 'editar_marcos',
]
export const CAN_ADMIN: Action[] = [...CAN_MEMBRO, 'configurar_time']
export const ana = { id: 1, email: 'ana@x.com', name: 'Ana', role: 'admin', created_at: '2026-11-01T00:00:00Z', removed_at: null, can: CAN_ADMIN }
export const beto = { id: 2, email: 'beto@x.com', name: 'Beto', role: 'membro', created_at: '2026-11-01T00:00:00Z', removed_at: null, can: CAN_MEMBRO }
export const dev = {
  where_stopped: '', where_stopped_at: null, how_to_test: '', branch: '', pause_reason: '', blocked_by: '', handoff_incomplete: false,
  decisions: [], files: [], todos: [], sessions: [], cost_usd: null, cost_restricted: false, last_seen: null,
}
export const card = (o: object = {}) => ({
  id: 1, key: 'PRD-1', project_id: 1, title: field('Login social'), goal: field('Entrar com Google'), done_when: field('Fluxo testado'),
  assignee_id: null, assigned_by: null, assigned_at: null, column: 'backlog', created_by: 1, created_at: '2026-11-18T10:00:00Z',
  canceled_at: null, type: 'tarefa', parent_id: null, parent_key: '', priority: 'media', points: null, labels: [], is_item: false, backlog_rank: null, created_via: '', epic_color: '', target_sprint: null, dev, synced: false, live: false, sync_stopped_at: null, ...o,
})
