import { render } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Action, Card, ImplView, SprintBoard, StoryView } from './types'

type Out = { status?: number; body?: unknown; text?: string; headers?: Record<string, string> }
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
    if ([204, 205, 304].includes(out.status ?? 200)) return new Response(null, { status: out.status, headers: out.headers })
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
  canceled_at: null, type: 'tarefa', parent_id: null, parent_key: '', priority: 'media', points: null, labels: [], is_item: false, backlog_rank: null, created_via: '', epic_color: '', target_sprint: null, story_key: '', local_key: '', dev, synced: false, live: false, sync_stopped_at: null, ...o,
})

const zeroCost = { cost_usd: 0, cost_restricted: false }
// Espelha o JSON de GET /api/sprint (internal/team/store/sprintboard.go).
export const sprintBoardFixture: SprintBoard = {
  sprint: {
    id: 1, number: 1, name: 'Sprint 1', goal: 'Login funcionando', state: 'ativo', scrum_master_id: null, ai_budget_usd: 300,
    started_at: '2026-11-19T08:00:00Z', ended_at: null, start_date: '2026-11-19', end_date: '2026-11-28',
    committed_points: 8, committed_unestimated: 1, delivered_points: null, created_at: '2026-11-19T10:00:00Z', created_by: 1,
  },
  team_name: 'Nobre Dev', days: 6, days_kind: 'faltam',
  summary: { accepted_points: 3, scope_points: 8, review_points: 5, unestimated: 1, cost: { cost_usd: 6.5, cost_restricted: false, partial: true }, unshared_sessions: 1, budget_usd: 300 },
  attention: { product_questions: 1, stale_cards: 1, stale_max_s: 10800 },
  items: [
    { key: 'PRD-1', title: 'Login social', type: 'historia', points: 3, epic_key: 'PRD-9', epic_title: 'Acesso', epic_color: 'azul', assignee_id: 2, state: 'concluido',
      signal: { kind: 'aceito', dot: 'cinza', member_id: 1, since: '2026-11-21T10:00:00Z' }, agent: 'claude', cost: { cost_usd: 1.5, cost_restricted: false }, product_questions: 0 },
    { key: 'PRD-2', title: 'Recuperar senha', type: 'historia', points: 5, epic_key: 'PRD-9', epic_title: 'Acesso', epic_color: 'azul', assignee_id: 2, state: 'revisao',
      signal: { kind: 'aguardando_aceite', dot: 'cinza', member_id: 1, since: '2026-11-22T10:00:00Z' }, agent: 'codex', cost: { cost_usd: null, cost_restricted: true }, product_questions: 1 },
    { key: 'PRD-3', title: 'Exportar relatório', type: 'tarefa', points: null, epic_key: '', epic_title: '', epic_color: '', assignee_id: null, state: 'a_fazer',
      signal: { kind: 'aberto', dot: 'cinza', member_id: 1, origin: 'Web do time' }, agent: '', cost: zeroCost, product_questions: 0 },
  ],
  planned: null,
}

// Espelha o JSON de GET /api/cards/{key}/story (internal/team/store/story.go).
export const storyFixture: StoryView = {
  item: card({ key: 'PRD-2', title: field('Recuperar senha'), is_item: true, type: 'historia', points: 5, column: 'revisao', backlog_rank: 1,
    created_origin: 'mcp', created_via: 'Claude', created_at: '2026-11-19T10:00:00Z' }) as Card,
  state: 'revisao',
  sprint: sprintBoardFixture.sprint,
  criteria: [
    { id: 1, pos: 1, text: 'Envia e-mail com link', checked_at: '2026-11-22T09:00:00Z', checked_by: 2, checked_origin: 'web', note: '' },
    { id: 2, pos: 2, text: 'Link expira em 1 hora', checked_at: null, checked_by: null, checked_origin: '', note: '' },
  ],
  impl: [{
    ...card({ id: 3, key: 'PRD-3', local_key: 'NAC-61', story_key: 'PRD-2', title: field('Fluxo de reset'), column: 'revisao', assignee_id: 2 }),
    status: 'revisao', plan: { done: 2, total: 4, risk: 'medio', tasks: [
      { n: 1, title: 'Rota', status: 'concluida' }, { n: 2, title: 'E-mail', status: 'concluida' },
      { n: 3, title: 'Tela', status: 'em_revisao' }, { n: 4, title: 'Testes', status: 'a_fazer' },
    ] }, sessions: 2,
  } as ImplView],
  questions: [{
    id: 1, card_id: 1, author_id: 2, text: 'O link vale para qualquer navegador?', origin: 'web', asked_by_side: 'dev', addressed_to: 'product',
    created_at: '2026-11-22T08:00:00Z', asked_at: null, answer: '', answered_by: null, answered_at: null, answer_origin: '',
  }],
  activity: [
    { at: '2026-11-22T07:00:00Z', kind: 'impl_created', card_key: 'PRD-3', local_key: 'NAC-61', member_id: 2, agent: '', field: '', old: '', new: '', origin: 'sync', text: '' },
    { at: '2026-11-22T08:00:00Z', kind: 'question', card_key: 'PRD-3', local_key: 'NAC-61', member_id: 2, agent: 'claude', field: '', old: '', new: '', origin: 'agent', text: 'O link vale para qualquer navegador?' },
  ],
  effort: { cost: { cost_usd: 1.5, cost_restricted: false }, duration_s: 3600, active_s: 1800, tokens: 36000, tokens_restricted: false },
  markdown: '# PRD-2 · Recuperar senha\n',
  package: '# PRD-2 · Recuperar senha\n',
}
