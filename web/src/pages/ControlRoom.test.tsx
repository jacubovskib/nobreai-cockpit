import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ControlRoom } from './ControlRoom'
import { HeaderBar } from '../app/HeaderBar'
import { CardsList } from './CardsList'
import { Board } from './Board'
import type { Overview, CardSummary } from '../api/types'
import { CurrencyContext } from '../ui/currency'

const total = { key: '', agent: '', day: '', sessions: 0, input: 0, output: 0, cache_write: 0, cache_read: 0, cost_usd: 0, unpriced: false }
const overview: Overview = {
  active: [],
  today: {
    active_agents: 0, cards_in_progress: 1, cards_without_live_session: 1, cards_manual: 0, cost_usd: 1.5, cost_unpriced: false, credits: 0,
    daily_limit_usd: 33, tokens_input: 1000, tokens_output: 500, tokens_cache_write: 0, tokens_cache_read: 0, per_agent: [],
  },
  alerts: [{ kind: 'stale', card_key: 'NAC-38', agent: 'claude', text: 'NAC-38 está em “Em andamento” sem sessão viva há 12 min.' }],
  no_card: [],
  events: [],
}
const card = (key: string, title: string): CardSummary =>
  ({ key, title, column: 'backlog', agent: 'claude', live: false, session_count: 0, totals: total, readiness: { items: [], met: 0, total: 5, ready: false } }) as unknown as CardSummary

// routes: "GET /api/x" ou "/api/x" (= GET) -> corpo, ou {status, body}, ou função.
type Reply = unknown
function mock(routes: Record<string, Reply>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{}', { status: 404 })
    const x = typeof r === 'function' ? (r as () => unknown)() : r
    if (x && typeof x === 'object' && 'status' in x && 'body' in x) {
      const o = x as { status: number; body: unknown }
      return new Response(JSON.stringify(o.body), { status: o.status })
    }
    return new Response(JSON.stringify(x), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => u === url && (i?.method ?? 'GET') === method).map(([, i]) => JSON.parse(i?.body ?? '{}'))
function wrap(ui: React.ReactNode, at = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}>{ui}</MemoryRouter></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

describe('ControlRoom', () => {
  it('mostra o alerta stale na navbar e a ação Mover para Pausado', async () => {
    const fn = mock({ '/api/overview': overview, '/api/settings': { currency: 'USD', brl_rate: 0 }, 'PATCH /api/cards/NAC-38': {} })
    wrap(<><HeaderBar /><ControlRoom /></>)
    expect(await screen.findByText('1 sem sessão viva')).toBeInTheDocument()
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    expect(await screen.findByText(/NAC-38 está em “Em andamento” sem sessão viva há 12 min/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Mover para Pausado' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Mover para Pausado' }))
    await waitFor(() => expect(calls(fn, 'PATCH', '/api/cards/NAC-38')).toEqual([{ column: 'pausado' }]))
  })

  it('mostra o alerta account_switch com o texto do servidor e Abrir card', async () => {
    const text = 'Conta bravonix em 91% do limite de 5h. Ao fim do turno, NAC-162 reabre na conta nobretech.'
    mock({ '/api/overview': { ...overview, alerts: [{ kind: 'account_switch', card_key: 'NAC-162', agent: 'claude', account: 'bravonix', text }] }, '/api/settings': { currency: 'USD', brl_rate: 0 } })
    wrap(<><HeaderBar /><ControlRoom /></>)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    expect(await screen.findByText(text)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Abrir card' })).toHaveAttribute('href', '/cards/NAC-162')
  })

  it('mostra o alerta account_switch_off só com texto e o link para Configuração › Contas', async () => {
    const text = 'Conta do Claude "bravonix" esgotada (limite de 5h). A troca automática está desligada — ligue em Configuração › Contas.'
    mock({
      '/api/overview': { ...overview, alerts: [{ kind: 'account_switch_off', card_key: '', agent: 'claude', account: 'bravonix', text, resets_at: '2999-01-01T00:00:00Z' }] },
      '/api/settings': { currency: 'USD', brl_rate: 0 },
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    const row = (await screen.findByRole('link', { name: 'Configuração › Contas' })).closest('div')!
    expect(row).toHaveTextContent(text)
    expect(screen.getByRole('link', { name: 'Configuração › Contas' })).toHaveAttribute('href', '/config#contas')
    expect(within(row.parentElement!).queryByRole('button')).toBeNull()
  })

  it('esconde o alerta account_switch_off quando o reset já passou no relógio do cliente', async () => {
    const text = 'Conta do Claude "bravonix" esgotada (limite de 5h). A troca automática está desligada — ligue em Configuração › Contas.'
    mock({
      '/api/overview': { ...overview, alerts: [...overview.alerts, { kind: 'account_switch_off', card_key: '', agent: 'claude', account: 'bravonix', text, resets_at: '2000-01-01T00:00:00Z' }] },
      '/api/settings': { currency: 'USD', brl_rate: 0 },
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    expect(await screen.findByText(/NAC-38 está em/)).toBeInTheDocument()
    expect(screen.queryByText(/esgotada/)).toBeNull()
  })

  describe('alerta account_switch: ações pela troca do card', () => {
    const sw = (o: object = {}) => ({
      session_id: 's1', card_key: 'NAC-162', from: 'bravonix', to: 'nobretech', window: 'five_hour', pct: 91, platform: true,
      state: 'pending', forced: false, old_terminal_id: 't1', new_terminal_id: '', error: '', created_at: '2026-12-07T10:00:00Z', ...o,
    })
    const alert = (text: string) => ({ ...overview, alerts: [{ kind: 'account_switch', card_key: 'NAC-162', agent: 'claude', account: 'bravonix', text }] })
    const Where = () => <output data-testid="where">{useLocation().pathname + useLocation().search}</output>
    const open = async () => {
      wrap(<><HeaderBar /><Where /></>)
      fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    }

    it('plataforma: Cancelar troca', async () => {
      const fn = mock({
        '/api/overview': alert('Conta bravonix em 91% do limite de 5h: NAC-162 reabre na conta nobretech ao fim do turno.'),
        '/api/settings': { currency: 'USD', brl_rate: 0 },
        // Troca mais nova de outra sessão do mesmo card, já concluída: não esconde a pendente.
        '/api/account-switches': [sw(), sw({ session_id: 's0', state: 'done', created_at: '2026-12-07T11:00:00Z' })],
        'POST /api/account-switches/s1/cancel': {},
      })
      await open()
      fireEvent.click(await screen.findByRole('button', { name: 'Cancelar troca' }))
      await waitFor(() => expect(calls(fn, 'POST', '/api/account-switches/s1/cancel')).toHaveLength(1))
      expect(screen.queryByRole('button', { name: 'Reabrir na plataforma' })).toBeNull()
    })

    it('sistema: Reabrir na plataforma e segue para o terminal novo', async () => {
      const fn = mock({
        '/api/overview': alert('Conta bravonix em 91% do limite de 5h: reabra NAC-162 na plataforma para seguir na conta nobretech.'),
        '/api/settings': { currency: 'USD', brl_rate: 0 },
        '/api/account-switches': [sw({ platform: false, state: 'held' })],
        'POST /api/account-switches/s1/reopen': { terminal_id: 'tn' },
      })
      await open()
      fireEvent.click(await screen.findByRole('button', { name: 'Reabrir na plataforma' }))
      await waitFor(() => expect(calls(fn, 'POST', '/api/account-switches/s1/reopen')).toHaveLength(1))
      await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/terminals?id=tn'))
      expect(screen.queryByRole('button', { name: 'Cancelar troca' })).toBeNull()
      // ao navegar, o popover do alerta fecha
      await waitFor(() => expect(screen.queryByRole('button', { name: 'Reabrir na plataforma' })).toBeNull())
      expect(screen.queryByRole('link', { name: 'Abrir card' })).toBeNull()
    })

    it('recusada do sistema: Tentar de novo segue para o terminal novo e fecha o popover', async () => {
      const fn = mock({
        '/api/overview': alert('Troca de conta de NAC-162 recusada: sem terminal livre'),
        '/api/settings': { currency: 'USD', brl_rate: 0 },
        '/api/account-switches': [sw({ platform: false, state: 'refused', error: 'sem terminal livre', old_terminal_id: '' })],
        'POST /api/account-switches/s1/retry': { terminal_id: 'tn' },
      })
      await open()
      fireEvent.click(await screen.findByRole('button', { name: 'Tentar de novo' }))
      await waitFor(() => expect(calls(fn, 'POST', '/api/account-switches/s1/retry')).toHaveLength(1))
      await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/terminals?id=tn'))
      await waitFor(() => expect(screen.queryByRole('link', { name: 'Abrir card' })).toBeNull())
    })

    it('recusada da plataforma: Tentar de novo (204) não navega e o popover segue aberto', async () => {
      const fn = vi.fn(async (url: string, init?: { method?: string }) => {
        const m = init?.method ?? 'GET'
        if (url === '/api/overview') return new Response(JSON.stringify(alert('Troca de conta de NAC-162 recusada: sem terminal livre')), { status: 200 })
        if (url === '/api/settings') return new Response(JSON.stringify({ currency: 'USD', brl_rate: 0 }), { status: 200 })
        if (url === '/api/account-switches') return new Response(JSON.stringify([sw({ state: 'refused', error: 'sem terminal livre', old_terminal_id: '' })]), { status: 200 })
        if (m === 'POST' && url === '/api/account-switches/s1/retry') return new Response(null, { status: 204 })
        return new Response('{}', { status: 404 })
      })
      vi.stubGlobal('fetch', fn)
      await open()
      fireEvent.click(await screen.findByRole('button', { name: 'Tentar de novo' }))
      await waitFor(() => expect(fn.mock.calls.filter(([u, i]) => u === '/api/account-switches/s1/retry' && i?.method === 'POST')).toHaveLength(1))
      await new Promise((r) => setTimeout(r, 30))
      expect(screen.getByTestId('where')).toHaveTextContent(/^\/$/)
      expect(screen.getByRole('link', { name: 'Abrir card' })).toBeInTheDocument()
    })

    it('cancelada da plataforma (dispensada): nenhum botão de troca no alerta', async () => {
      mock({
        '/api/overview': alert('Conta bravonix em 91% do limite de 5h: NAC-162 reabre na conta nobretech ao fim do turno.'),
        '/api/settings': { currency: 'USD', brl_rate: 0 },
        '/api/account-switches': [sw({ state: 'cancelled', error: 'sem terminal livre', old_terminal_id: '' })],
      })
      await open()
      expect(await screen.findByRole('link', { name: 'Abrir card' })).toBeInTheDocument()
      await new Promise((r) => setTimeout(r, 20))
      for (const name of ['Cancelar troca', 'Reabrir na plataforma', 'Tentar de novo', 'Dispensar']) expect(screen.queryByRole('button', { name })).toBeNull()
    })

    it('recusada: Tentar de novo e Dispensar; o 409 aparece em texto', async () => {
      const fn = mock({
        '/api/overview': alert('Troca de conta de NAC-162 recusada: sem terminal livre'),
        '/api/settings': { currency: 'USD', brl_rate: 0 },
        '/api/account-switches': [sw({ state: 'refused', error: 'sem terminal livre', old_terminal_id: '' })],
        'POST /api/account-switches/s1/retry': { status: 409, body: { error: 'a troca já começou' } },
        'POST /api/account-switches/s1/dismiss': {},
      })
      await open()
      fireEvent.click(await screen.findByRole('button', { name: 'Tentar de novo' }))
      await waitFor(() => expect(calls(fn, 'POST', '/api/account-switches/s1/retry')).toHaveLength(1))
      expect(await screen.findByText('a troca já começou')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Dispensar' }))
      await waitFor(() => expect(calls(fn, 'POST', '/api/account-switches/s1/dismiss')).toHaveLength(1))
      expect(screen.queryByRole('button', { name: 'Cancelar troca' })).toBeNull()
    })

    it('sem a troca na lista: nenhum botão de troca', async () => {
      mock({
        '/api/overview': alert('Troca de conta de NAC-162 recusada: sem terminal livre'),
        '/api/settings': { currency: 'USD', brl_rate: 0 },
        '/api/account-switches': [sw({ card_key: 'NAC-9', state: 'refused' })],
      })
      await open()
      expect(await screen.findByRole('link', { name: 'Abrir card' })).toBeInTheDocument()
      await new Promise((r) => setTimeout(r, 20))
      for (const name of ['Cancelar troca', 'Reabrir na plataforma', 'Tentar de novo', 'Dispensar']) expect(screen.queryByRole('button', { name })).toBeNull()
    })
  })

  it('não exibe sessões sem card no Overview mesmo quando a API retorna no_card', async () => {
    const noCard = {
      id: 's1', agent: 'claude', project_id: 7, cwd: '/home/x/site', started_at: new Date().toISOString(),
      usage: total, unpriced: false,
    }
    mock({ '/api/overview': { ...overview, alerts: [], no_card: [noCard] }, '/api/settings': {} })
    wrap(<ControlRoom />)
    expect(await screen.findByRole('heading', { name: 'Overview', level: 1 })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Sessões sem card' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Criar card desta sessão' })).not.toBeInTheDocument()
  })

  it('exibe o resumo do dia anterior com implementados, a continuar e custo por modelo', async () => {
    const yesterday = {
      date: '2026-12-04',
      implemented: [{ key: 'NAC-10', title: 'Login OAuth', column: 'concluido' as const, project_id: 1, cost_usd: 4.5 }],
      to_continue: [{
        key: 'NAC-11', title: 'Sync AWS', column: 'pausado' as const, project_id: 1,
        where_stopped: 'Falta conectar gRPC', tasks_done: 1, tasks_total: 3, todos_open: 2, cost_usd: 1.5,
      }],
      by_model: [
        { model: 'claude-opus-4-6', agent: 'claude', cost_usd: 4.5, input: 100000, output: 50000, cache_write: 0, cache_read: 0 },
        { model: 'gemini-4-neon', agent: 'agy', cost_usd: 1.5, input: 80000, output: 20000, cache_write: 0, cache_read: 0 },
      ],
      cost_usd: 6,
    }
    mock({
      '/api/overview': { ...overview, alerts: [], yesterday },
      '/api/settings': { currency: 'USD', brl_rate: 0 },
      '/api/projects': [{ id: 1, name: 'cockpit', path: '/w/cockpit', capture: true }],
    })
    wrap(<ControlRoom />)
    const sec = await screen.findByRole('region', { name: 'Resumo do dia anterior' })
    expect(within(sec).getByText('Login OAuth')).toBeInTheDocument()
    expect(within(sec).getByText('Sync AWS')).toBeInTheDocument()
    expect(within(sec).getByText('Falta conectar gRPC')).toBeInTheDocument()
    expect(within(sec).getByText('1/3 tarefas')).toBeInTheDocument()
    expect(within(sec).getByText('2 pendências')).toBeInTheDocument()
    expect(within(sec).getByText('claude-opus-4-6')).toBeInTheDocument()
    expect(within(sec).getByText('gemini-4-neon')).toBeInTheDocument()
    expect(within(sec).getByText('US$ 6,00')).toBeInTheDocument()
  })

  it('sessão com processo morto mostra "processo encerrado há N min", não "Ao vivo"', async () => {
    const dead = {
      id: 'claude:1', agent: 'claude', model: 'opus', started_at: new Date(Date.now() - 3600_000).toISOString(),
      pid_dead_at: new Date(Date.now() - 7 * 60_000).toISOString(), ended_at: null,
      card: { key: 'NAC-38', title: 'OAuth' }, last_activity: '', session_usage: total, card_totals: total, readiness: null,
    }
    mock({ '/api/overview': { ...overview, active: [dead] }, '/api/settings': {} })
    wrap(<ControlRoom />)
    expect(await screen.findByText('processo encerrado há 7 min')).toBeInTheDocument()
    expect(screen.queryByText(/Ao vivo/)).not.toBeInTheDocument()
  })

  it('Ver terminal casa a sessão pelo pid e, sem pid igual, pelo card', async () => {
    const sess = (id: string, pid: number, key: string | null) => ({
      id, agent: 'claude', model: 'opus', pid, started_at: new Date().toISOString(), pid_dead_at: null, ended_at: null,
      card: key ? { key, title: key } : null, last_activity: '', session_usage: total, card_totals: total, readiness: null,
    })
    const term = (id: string, pid: number, card_key: string) => ({ id, card_key, agent: 'claude', origin: 'nobre run', title: '', pid, started_at: new Date().toISOString(), ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 1 })
    mock({
      '/api/overview': { ...overview, alerts: [], active: [sess('a', 100, null), sess('b', 200, 'NAC-5'), sess('c', 300, 'NAC-6'), sess('d', 400, null)] },
      '/api/settings': {},
      // tD é do card NAC-5 mas pertence à sessão d (pid 400): não serve de fallback para b.
      '/api/terminals': [term('tA', 100, ''), term('tD', 400, 'NAC-5'), term('tB', 999, 'NAC-5'), term('tC', 300, 'NAC-6')],
    })
    wrap(<ControlRoom />)
    await waitFor(() => expect(screen.getAllByRole('link', { name: 'Ver terminal' })).toHaveLength(4))
    const hrefs = screen.getAllByRole('link', { name: 'Ver terminal' }).map((l) => l.getAttribute('href'))
    expect(hrefs).toEqual(['/terminals?id=tA', '/terminals?id=tB', '/terminals?id=tC', '/terminals?id=tD'])
  })

  it('limite no widget do header: texto segue a ação, marcador em warn_pct e "+ sem preço" no uso misto', async () => {
    const per_agent = [
      { agent: 'claude', spent_usd: 5, daily_usd: 10, pct: 50, warn_pct: 60, action: 'pause', unpriced: true },
      { agent: 'codex', spent_usd: 1, daily_usd: 10, pct: 10, warn_pct: 80, action: 'warn', unpriced: false },
    ]
    mock({ '/api/overview': { ...overview, today: { ...overview.today, per_agent } }, '/api/settings': {} })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: 'Custo hoje × limite diário' }))
    expect(await screen.findByText(/Claude Code: em 100% o agente é bloqueado \(a partir da próxima etapa\)/)).toBeInTheDocument()
    expect(screen.getByText(/Codex: em 100% só avisa/)).toBeInTheDocument()
    expect(screen.queryByText(/a sessão é pausada/)).not.toBeInTheDocument()
    expect(screen.getByTestId('warn-marker-claude')).toHaveStyle({ left: '60%' })
    expect(screen.getByTestId('warn-marker-codex')).toHaveStyle({ left: '80%' })
    expect(screen.getByText('+ sem preço')).toBeInTheDocument()
  })

  it('gasto de hoje por agente no widget do header abre ao passar o mouse e mostra os créditos ao lado', async () => {
    const per_agent = [
      { agent: 'claude', spent_usd: 5, daily_usd: 10, pct: 50, warn_pct: 80, action: 'warn', unpriced: false, credits: 0 },
      { agent: 'kiro', spent_usd: 0, daily_usd: 0, pct: 0, warn_pct: 0, action: '', unpriced: false, credits: 12.5 },
    ]
    mock({ '/api/overview': { ...overview, today: { ...overview.today, per_agent } }, '/api/settings': {} })
    wrap(<HeaderBar />)
    const trigger = await screen.findByRole('button', { name: 'Custo hoje × limite diário' })
    fireEvent.mouseEnter(trigger.parentElement!)
    const kiro = await screen.findByTitle('Kiro: sem limite diário')
    expect(kiro).toHaveTextContent('US$ 0,00 · 12,50 créditos / sem limite')
    expect(screen.getByTitle(/^Claude Code:/)).not.toHaveTextContent(/créditos/)
  })

  it('contexto das sessões no widget do header abre ao clicar ou passar o mouse', async () => {
    mock({
      '/api/overview': { ...overview, alerts: [] },
      '/api/settings': {},
      '/api/context/live': [
        { id: 's1', card_key: 'NAC-42', card_title: 'Cache', tokens: 120000, window_tokens: 200000, pct: 60, over80: false, rewrite: false, idle_over_ttl: false },
      ],
    })
    wrap(<HeaderBar />)
    await screen.findByText('1 · 60%')
    const btn = screen.getByRole('button', { name: 'Contexto das sessões' })
    fireEvent.click(btn)
    expect(await screen.findByText('Contexto das sessões vivas')).toBeInTheDocument()
    expect(screen.getByText('NAC-42')).toBeInTheDocument()
    expect(screen.getByText('Cache')).toBeInTheDocument()
  })

  it('Nova tarefa cria o card com o projeto escolhido', async () => {
    const fn = mock({
      '/api/overview': { ...overview, alerts: [] }, '/api/settings': {},
      '/api/projects': [{ id: 3, name: 'portal-api', path: '/p', capture: true }],
      'POST /api/cards': { key: 'NAC-10' },
    })
    wrap(<ControlRoom />)
    fireEvent.click(await screen.findByRole('button', { name: 'Nova tarefa' }))
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Webhook' } })
    await screen.findByRole('option', { name: 'portal-api' })
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/cards')).toEqual([{ title: 'Webhook', project_id: 3, type: 'tarefa', priority: 'media', assignee: '', due_at: '', goal: '', done_when: '' }]))
  })

  it('Nova tarefa sem projeto orienta a cadastrar', async () => {
    mock({ '/api/overview': { ...overview, alerts: [] }, '/api/settings': {}, '/api/projects': [] })
    wrap(<ControlRoom />)
    fireEvent.click(await screen.findByRole('button', { name: 'Nova tarefa' }))
    expect(await screen.findByRole('link', { name: 'Cadastre um projeto em Configuração' })).toHaveAttribute('href', '/config')
  })

  it('mostra título Overview, esconde Sessões sem card quando vazio e recolhe Eventos dos hooks', async () => {
    const ev = { id: 1, session_id: 's1', card_id: null, kind: 'file_edit', data: { path: 'cmd/main.go' }, at: new Date().toISOString() }
    mock({ '/api/overview': { ...overview, alerts: [], no_card: [], events: [ev] }, '/api/settings': {} })
    wrap(<ControlRoom />)
    expect(await screen.findByRole('heading', { name: 'Overview', level: 1 })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Sessões sem card' })).not.toBeInTheDocument()
    const toggle = screen.getByRole('button', { name: 'Mostrar eventos' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(screen.getByRole('button', { name: 'Ocultar eventos' })).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('cmd/main.go')).toBeInTheDocument()
  })
  it.each([
    [2, 1, 0, '1 manual'],
    [3, 2, 1, '1 sem sessão viva · 2 manuais'],
    [1, 0, 0, 'todos com sessão viva'],
    [0, 0, 0, 'nenhum'],
  ])('resumo de %i em andamento (%i manuais, %i parados): %s', async (cards_in_progress, cards_manual, cards_without_live_session, sub) => {
    mock({ '/api/overview': { ...overview, today: { ...overview.today, cards_in_progress, cards_manual, cards_without_live_session }, alerts: [] } })
    wrap(<ControlRoom />)
    const metric = within(await screen.findByRole('region', { name: 'Resumo de hoje' }))
    expect(metric.getByText(sub)).toBeInTheDocument()
  })
})

describe('Board', () => {
  const mk = (key: string, column: string, agent: string, extra = {}) => ({ ...card(key, 't-' + key), column, agent, ...extra })
  const cards = [mk('NAC-1', 'backlog', 'claude'), mk('NAC-2', 'backlog', 'codex')]

  it('botão ⋯ abre as colunas e envia PATCH column', async () => {
    const fn = mock({ '/api/cards': cards, 'PATCH /api/cards/NAC-1': {} })
    wrap(<Board />)
    fireEvent.click(await screen.findByRole('button', { name: 'Ações de NAC-1' }))
    fireEvent.click(within(screen.getByRole('group', { name: 'Mover NAC-1 para' })).getByRole('button', { name: 'Revisão' }))
    await waitFor(() => expect(calls(fn, 'PATCH', '/api/cards/NAC-1')).toEqual([{ column: 'revisao' }]))
  })

  it('falha no PATCH mostra o erro do servidor e mantém a coluna', async () => {
    mock({ '/api/cards': cards, 'PATCH /api/cards/NAC-1': { status: 409, body: { error: 'movimento recusado' } } })
    wrap(<Board />)
    fireEvent.click(await screen.findByRole('button', { name: 'Ações de NAC-1' }))
    fireEvent.click(within(screen.getByRole('group', { name: 'Mover NAC-1 para' })).getByRole('button', { name: 'Concluído' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('movimento recusado')
    const backlog = screen.getByRole('region', { name: 'Backlog' })
    expect(within(backlog).getByText('t-NAC-1')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Concluído' })).queryByText('t-NAC-1')).not.toBeInTheDocument()
  })

  it('filtro por agente via listbox esconde cards de outros agentes', async () => {
    mock({ '/api/cards': cards })
    wrap(<Board />)
    await screen.findByText('t-NAC-1')
    fireEvent.click(screen.getByRole('button', { name: 'Filtrar por agente' }))
    fireEvent.click(screen.getByRole('option', { name: 'Codex' }))
    expect(screen.queryByText('t-NAC-1')).not.toBeInTheDocument()
    expect(screen.getByText('t-NAC-2')).toBeInTheDocument()
  })

  it('processo morto mostra "processo encerrado há N min", não "ao vivo"', async () => {
    const pid_dead_at = new Date(Date.now() - 5 * 60_000).toISOString()
    mock({ '/api/cards': [mk('NAC-4', 'em_andamento', 'claude', { live: false, pid_dead_at, last_activity_at: pid_dead_at })] })
    wrap(<Board />)
    expect(await screen.findByText('processo encerrado há 5 min')).toBeInTheDocument()
    expect(screen.queryByText('ao vivo')).not.toBeInTheDocument()
  })

  it('explica que card em andamento sem agente aparece como manual', async () => {
    mock({ '/api/cards': cards })
    wrap(<Board />)
    expect(await screen.findByText('Arrastar um card é permitido; em “Em andamento” sem agente ele aparece como “manual”.')).toBeInTheDocument()
    expect(screen.getByText('As colunas seguem as sessões dos agentes; trabalho sem agente aparece como manual')).toBeInTheDocument()
    expect(screen.queryByText(/o daemon reconcilia/)).not.toBeInTheDocument()
  })

  it('custo respeita BRL da configuração', async () => {
    mock({ '/api/cards': [mk('NAC-5', 'pausado', 'claude', { session_count: 1, totals: { ...total, cost_usd: 2 } })] })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}><MemoryRouter>
        <CurrencyContext.Provider value={{ currency: 'BRL', rate: 5 }}><Board /></CurrencyContext.Provider>
      </MemoryRouter></QueryClientProvider>,
    )
    expect(await screen.findByText('R$ 10,00')).toBeInTheDocument()
  })

  it('sem last_activity_at mostra "sem sessão viva"', async () => {
    mock({ '/api/cards': [mk('NAC-3', 'em_andamento', 'claude', { last_activity_at: null })] })
    wrap(<Board />)
    expect(await screen.findByText('sem sessão viva')).toBeInTheDocument()
    expect(screen.queryByText(/há 0 min/)).not.toBeInTheDocument()
  })
})

describe('CardsList', () => {
  it('card manual aparece como "Manual" na lista', async () => {
    mock({ '/api/cards': [{ ...card('NAC-1', 'Revisar contrato'), column: 'em_andamento', manual: true }] })
    wrap(<CardsList />)
    expect(await screen.findByText('Manual · Em andamento')).toBeInTheDocument()
  })
  it('filtra por texto', async () => {
    mock({ '/api/cards': [card('NAC-1', 'Migrar OAuth'), card('NAC-2', 'Cache Redis')] })
    wrap(<CardsList />)
    expect(await screen.findByText('Migrar OAuth')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Buscar cards'), { target: { value: 'redis' } })
    expect(screen.queryByText('Migrar OAuth')).not.toBeInTheDocument()
    expect(screen.getByText('Cache Redis')).toBeInTheDocument()
  })
})

describe('ControlRoom · worktrees', () => {
  it('mostra o worktree de cada agente ativo e liga à página de worktrees', async () => {
    const active = {
      id: 'claude:wt', agent: 'claude', model: 'claude-opus-5-5', started_at: new Date().toISOString(), pid_dead_at: null,
      cwd: '/w/api-oauth/auth', worktree: '/w/api-oauth', worktree_linked: true, branch: 'feat/oauth',
      card: null, last_activity: '', session_usage: total, card_totals: total, readiness: null,
    }
    mock({ '/api/overview': { ...overview, alerts: [], active: [active] }, '/api/settings': {} })
    wrap(<ControlRoom />)
    const tag = await screen.findByRole('link', { name: 'Worktree api-oauth, branch feat/oauth' })
    expect(tag).toHaveAttribute('href', '/worktrees')
    expect(tag).toHaveAttribute('title', '/w/api-oauth')
  })
})

describe('ControlRoom · projeto', () => {
  const base = { agent: 'claude', model: 'm', started_at: new Date().toISOString(), pid_dead_at: null, worktree: '', worktree_linked: false, branch: '', card: null, last_activity: '', session_usage: total, card_totals: total, readiness: null }
  const routes = {
    '/api/overview': { ...overview, alerts: [], active: [{ ...base, id: 'a', project_id: 2 }, { ...base, id: 'b', project_id: null }] },
    '/api/settings': {}, '/api/projects': [{ id: 1, name: 'api', path: '/w/api', capture: true }, { id: 2, name: 'site', path: '/w/site', capture: true }],
  }
  for (const at of ['/', '/?projeto=1']) {
    it(`ignora o seletor (${at}) e mostra as etiquetas`, async () => {
      mock(routes)
      wrap(<ControlRoom />, at)
      expect(await screen.findByText('site')).toBeInTheDocument()
      expect(screen.getByText('Sem projeto')).toBeInTheDocument()
      expect(screen.getAllByText(/^Ao vivo · /)).toHaveLength(2)
    })
  }
  const integ = (key: string, action: string, text: string) => ({
    ...overview, alerts: [{ kind: 'integration', card_key: '', agent: 'claude', text, integration: { key, text, action, again: false } }],
  })

  it('integration alert rtk reativa direto na navbar', async () => {
    const fn = mock({
      '/api/overview': integ('rtk', 'rtk', 'O hook do RTK sumiu do ~/.claude/settings.json.'),
      '/api/settings': {},
      'POST /api/rtk': { output: 'ok', backup: '/b', status: {} },
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reativar' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/rtk')).toEqual([{ action: 'activate' }]))
  })

  it('integration alert asks before reinstalling', async () => {
    const fn = mock({
      '/api/overview': integ('hooks', 'reinstall', 'Os hooks do Cockpit sumiram do ~/.claude/settings.json.'),
      '/api/settings': {},
      '/api/agents/claude/install/plan': { changed: ['Stop', 'SessionEnd'], backup: '', messages: [] },
      'POST /api/agents/claude/install': { changed: ['Stop', 'SessionEnd'], backup: '/b', messages: ['Hooks instalados.'] },
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reinstalar' }))
    expect(await screen.findByText('Vai alterar: Stop, SessionEnd. O resto do arquivo não muda.')).toBeInTheDocument()
    expect(calls(fn, 'POST', '/api/agents/claude/install')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/agents/claude/install')).toHaveLength(1))
    expect(await screen.findByText('Hooks instalados.')).toBeInTheDocument()
    expect(screen.getByText(/reinicie-as/)).toBeInTheDocument()
  })

  it('reinstalling only the skill does not ask to restart sessions', async () => {
    mock({
      '/api/overview': integ('skill', 'reinstall', 'A skill do Cockpit está desatualizada.'),
      '/api/settings': {},
      '/api/agents/claude/install/plan': { changed: ['skill'], backup: '', messages: [] },
      'POST /api/agents/claude/install': { changed: ['skill'], backup: '', messages: ['Skill instalada.'] },
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reinstalar' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Confirmar' }))
    expect(await screen.findByText('Skill instalada.')).toBeInTheDocument()
    expect(screen.queryByText(/reinicie-as/)).not.toBeInTheDocument()
  })

  it('empty install plan says nothing to change', async () => {
    mock({
      '/api/overview': integ('hooks', 'reinstall', 'Os hooks do Cockpit sumiram do ~/.claude/settings.json.'),
      '/api/settings': {},
      '/api/agents/claude/install/plan': { changed: [], backup: '', messages: [] },
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reinstalar' }))
    expect(await screen.findByText('Nada a alterar.')).toBeInTheDocument()
    expect(screen.queryByText(/Vai alterar/)).not.toBeInTheDocument()
  })

  it('statusline alert offers keep current', async () => {
    const fn = mock({
      '/api/overview': integ('statusline', 'statusline', 'A status line do Cockpit foi trocada por outro comando.'),
      '/api/settings': {},
      'POST /api/agents/claude/statusline': {},
      'POST /api/integration/statusline/ignore': {},
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Restaurar a do Cockpit' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/agents/claude/statusline')).toEqual([{ action: 'install' }]))
    fireEvent.click(screen.getByRole('button', { name: 'Manter a atual' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/integration/statusline/ignore')).toHaveLength(1))
  })

  it('ignore posts to the item key', async () => {
    const fn = mock({
      '/api/overview': integ('hooks', 'reinstall', 'Os hooks do Cockpit sumiram.'),
      '/api/settings': {},
      'POST /api/integration/hooks/ignore': {},
    })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Ignorar' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/integration/hooks/ignore')).toHaveLength(1))
  })

  it('restart alert has no buttons', async () => {
    mock({ '/api/overview': integ('daemon', 'restart', 'O Cockpit foi atualizado; reinicie o daemon (make restart).'), '/api/settings': {} })
    wrap(<HeaderBar />)
    fireEvent.click(await screen.findByRole('button', { name: /Precisa de atenção/ }))
    expect(await screen.findByText('make restart')).toHaveClass('mono')
    expect(screen.queryByRole('button', { name: 'Reinstalar' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Ignorar' })).not.toBeInTheDocument()
  })
})
