import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { CardPage } from './CardPage'
import { ContinuePanel } from './card/ContinuePanel'
import type { CardDetail } from '../api/types'

vi.mock('../ui/TerminalView', () => ({ TerminalView: ({ id, readonly }: { id: string; readonly?: boolean }) => <div data-testid="tv">{id}{readonly ? ' (somente assistir)' : ''}</div> }))

const tot = (o: object = {}) => ({ key: '', agent: '', day: '', sessions: 1, input: 820000, output: 121000, cache_write: 100000, cache_read: 41000, cost_usd: 4.82, unpriced: false, ...o })
const sess = { id: 's1', agent: 'claude', started_at: '2026-11-05T10:00:00Z', last_event_at: '2026-11-05T10:40:00Z', ended_at: null, usage: tot(), unpriced: false }
const detail = {
  id: 1, key: 'NAC-42', title: 'Migrar autenticação', goal: 'Trocar por OAuth2', done_when: '', how_to_test: '',
  where_stopped: 'Falta store.Delete', where_stopped_at: null, branch: 'feat/oauth2', project_id: 1, column: 'revisao',
  content: {
    decisions: [{ id: 1, what: 'PKCE obrigatório', why: 'IdP exige' }],
    files: [{ id: 1, path: 'internal/auth/oauth.go', lines: 'todo', why: 'Fluxo' }],
    todos: [{ id: 5, card_id: 1, text: 'Apagar token', done: false }],
    questions: [{ id: 9, card_id: 1, text: 'Revogar tudo?', answer: '' }],
  },
  sessions: [sess], totals: tot(), live: sess,
  readiness: { met: 4, total: 5, ready: false, items: [{ rule: 'a', label: 'Onde parei preenchido', ok: true }, { rule: 'b', label: 'Todos feitos', ok: false }] },
  touched_files: [{ path: 'a.go', kind: 'editado', count: 2, last_at: '' }, { path: 'b.go', kind: 'lido', count: 1, last_at: '' }],
} as unknown as CardDetail

type Reply = unknown
function mock(routes: Record<string, Reply>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{"error":"não encontrado"}', { status: 404 })
    if (r && typeof r === 'object' && 'status' in r && 'body' in r) {
      const o = r as { status: number; body: unknown }
      return new Response(JSON.stringify(o.body), { status: o.status })
    }
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const bodies = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => u === url && (i?.method ?? 'GET') === method).map(([, i]) => JSON.parse(i?.body ?? '{}'))
const prompts = [
  { slug: 'a', name: 'Revisar', is_default_handoff: false },
  { slug: 'retomar', name: 'Retomar card', is_default_handoff: true },
]
const base = { '/api/agents': [{ agent: 'claude', installable: true, status_line: true, detection: { found: true, path: '/usr/bin/claude', version: '2', checks: [] } }], '/api/settings': { currency: 'USD', brl_rate: 0 }, '/api/limits': [{ agent: 'claude', card_usd: 12, daily_usd: 0, warn_pct: 80, action: 'warn' }], '/api/projects': [{ id: 1, name: 'portal-api' }], '/api/prompts': prompts }
function wrap(ui: React.ReactNode, path = '/cards/NAC-42') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}><Routes><Route path="/cards/:key" element={ui} /></Routes></MemoryRouter>
    </QueryClientProvider>,
  )
}
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear() })

describe('CardPage', () => {
  it('mostra a chave do time e a local', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...detail, team_key: 'PRD-3' } })
    wrap(<CardPage />)
    expect(await screen.findByText('PRD-3')).toBeInTheDocument()
    expect(screen.getByText('· NAC-42')).toBeInTheDocument()
    expect(screen.getByText('do time')).toBeInTheDocument()
  })

  it('mostra área de resumo técnico para card do time e dispara POST /summarize', async () => {
    const fn = mock({
      ...base,
      '/api/cards/NAC-42': { ...detail, team_key: 'PRD-3' },
      'POST /api/cards/NAC-42/summarize': { summary: 'Resumo técnico pronto', updated_at: '2026-12-05T11:00:00Z' },
    })
    wrap(<CardPage />)
    expect(await screen.findByRole('heading', { name: 'Resumo técnico (PM / Modo time)' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Gerar resumo com agente' }))
    await waitFor(() => expect(fn.mock.calls.some(([u, i]) => u === '/api/cards/NAC-42/summarize' && i?.method === 'POST')).toBe(true))
  })

  it('permite editar título, pessoa e prazo, e trocar para aba Contexto do agente', async () => {
    const fn = mock({
      ...base,
      '/api/cards/NAC-42': detail,
      '/api/cards/NAC-42/resume': { markdown: '# Retomada\nConteúdo do pacote' },
      'PATCH /api/cards/NAC-42': {},
    })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Editar título' }))
    fireEvent.change(screen.getByLabelText('Editar título do card'), { target: { value: 'Novo título' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toContainEqual({ title: 'Novo título' }))

    const pessoa = screen.getByLabelText('Pessoa responsável')
    fireEvent.change(pessoa, { target: { value: 'Breno' } })
    fireEvent.blur(pessoa)
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toContainEqual({ assignee: 'Breno' }))

    fireEvent.change(screen.getByLabelText('Prazo do card'), { target: { value: '2026-12-10' } })
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toContainEqual({ due_at: '2026-12-10' }))

    // Testa a aba Arquivos e a prévia do pacote de retomada
    fireEvent.click(screen.getByRole('tab', { name: /Arquivos/ }))
    expect(await screen.findByText('internal/auth/oauth.go')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Ver o pacote de retomada' }))
    expect(await screen.findByRole('heading', { name: 'Pacote de retomada (prévia)' })).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Copiar pacote' })).toBeInTheDocument()
  })
  it('mostra o documento de handoff e o painel Continuar sob demanda', async () => {
    mock({ ...base, '/api/cards/NAC-42': detail })
    wrap(<CardPage />)
    expect(await screen.findByRole('heading', { name: 'Onde parei' })).toBeInTheDocument()
    expect(screen.getByText('4 de 5')).toBeInTheDocument()
    expect(screen.getByText('Falta store.Delete')).toBeInTheDocument()
    expect(screen.getByText('Total do card')).toBeInTheDocument()
    expect(screen.getByText('nobre resume NAC-42')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Continuar com/ }))
    expect(await screen.findByRole('button', { name: 'Iniciar Claude Code neste card' })).toBeEnabled()
    fireEvent.click(screen.getByRole('tab', { name: /Arquivos/ }))
    expect(screen.getByText(/2 arquivos tocados/)).toBeInTheDocument()
    expect(screen.queryByText('a.go')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Ver arquivos tocados' }))
    expect(screen.getByText('a.go')).toBeInTheDocument()
  })

  it('sessão filha mostra a marca "outra janela"; a principal não', async () => {
    const child = { ...sess, id: 's2', parent_session_id: 's1' }
    mock({ ...base, '/api/cards/NAC-42': { ...detail, sessions: [{ ...sess, parent_session_id: '' }, child] } })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('tab', { name: /Sessões & Contexto/ }))
    expect(await screen.findAllByText('outra janela')).toHaveLength(1)
  })

  it('processo da sessão morto: mostra "processo encerrado há N min", não "ao vivo"', async () => {
    const dead = { ...sess, card_id: 1, pid_dead_at: new Date(Date.now() - 4 * 60_000).toISOString() }
    mock({ ...base, '/api/cards/NAC-42': { ...detail, column: 'em_andamento', sessions: [dead], live: null } })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('tab', { name: /Sessões & Contexto/ }))
    expect(await screen.findByText('processo encerrado há 4 min')).toBeInTheDocument()
    expect(screen.queryByText(/ao vivo/i)).not.toBeInTheDocument()
  })

  it('card manual mostra o selo e a pessoa no topo', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...detail, column: 'em_andamento', sessions: [], live: null, manual: true, assignee: 'ana' } })
    wrap(<CardPage />)
    expect(await screen.findByText('Manual · Em andamento')).toBeInTheDocument()
    expect(screen.getByText('manual · ana')).toBeInTheDocument()
  })

  it('card inexistente mostra Card não encontrado', async () => {
    mock({ ...base })
    wrap(<CardPage />)
    expect(await screen.findByText('Card não encontrado')).toBeInTheDocument()
  })

  it('edita onde parei via PATCH', async () => {
    const fn = mock({ ...base, '/api/cards/NAC-42': detail, 'PATCH /api/cards/NAC-42': {} })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Editar onde parei' }))
    fireEvent.change(screen.getByLabelText('onde parei'), { target: { value: 'novo texto' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar onde parei' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([{ where_stopped: 'novo texto' }]))
  })

  it('adiciona e marca todo, responde pergunta, aprova', async () => {
    const fn = mock({
      ...base, '/api/cards/NAC-42': detail,
      'POST /api/cards/NAC-42/todos': {}, 'PATCH /api/todos/5': {}, 'PATCH /api/questions/9': {}, 'PATCH /api/cards/NAC-42': {},
    })
    wrap(<CardPage />)
    fireEvent.change(await screen.findByLabelText('Novo item'), { target: { value: 'Docs' } })
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar item' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/todos')).toEqual([{ text: 'Docs' }]))
    fireEvent.click(screen.getByLabelText('Apagar token'))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/todos/5')).toEqual([{ done: true }]))
    fireEvent.change(screen.getByLabelText('Responder pergunta: Revogar tudo?'), { target: { value: 'sim' } })
    fireEvent.click(screen.getByRole('button', { name: 'Responder' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/questions/9')).toEqual([{ answer: 'sim' }]))
    fireEvent.click(screen.getByRole('button', { name: 'Aprovar e concluir' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([{ column: 'concluido' }]))
  })

  it('mostra as marcas do card', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...detail, column: 'pausado', pause_reason: 'limite de custo', handoff_incomplete: true } })
    wrap(<CardPage />)
    expect(await screen.findByText('pausado por limite de custo')).toBeInTheDocument()
    expect(screen.getByText('handoff incompleto')).toBeInTheDocument()
  })

  it('sem a marca de handoff incompleto quando o card já está pronto', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...detail, column: 'pausado', handoff_incomplete: true, readiness: { ...detail.readiness, ready: true } } })
    wrap(<CardPage />)
    await screen.findByRole('heading', { name: 'Onde parei' })
    expect(screen.queryByText('handoff incompleto')).not.toBeInTheDocument()
    expect(screen.queryByText('pausado por limite de custo')).not.toBeInTheDocument()
  })

  it('salva o bloqueio do card', async () => {
    const fn = mock({ ...base, '/api/cards/NAC-42': { ...detail, blocked_by: '' }, 'PATCH /api/cards/NAC-42': {} })
    wrap(<CardPage />)
    fireEvent.change(await screen.findByLabelText('Bloqueado por'), { target: { value: 'NAC-4' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar bloqueio' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([{ blocked_by: 'NAC-4' }]))
  })

  it('mostra o erro do daemon ao bloquear por chave inexistente', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...detail, blocked_by: '' }, 'PATCH /api/cards/NAC-42': { status: 404, body: { error: 'card NAC-99 não encontrado' } } })
    wrap(<CardPage />)
    fireEvent.change(await screen.findByLabelText('Bloqueado por'), { target: { value: 'NAC-99' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar bloqueio' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('card NAC-99 não encontrado')
  })

  it('mostra o pacote de retomada sob demanda', async () => {
    mock({ ...base, '/api/cards/NAC-42': detail, '/api/cards/NAC-42/resume': { markdown: '# NAC-42 pacote' } })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Ver o pacote de retomada' }))
    expect(await screen.findByText('# NAC-42 pacote')).toBeInTheDocument()
  })
})

describe('ContinuePanel', () => {
  it('mostra a prévia do texto que o Continuar envia, para o prompt escolhido', async () => {
    const fn = mock({ ...base, 'POST /api/cards/NAC-42/continue/preview': { text: 'Você está continuando o card NAC-42.', prompt_slug: 'retomar' } })
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await screen.findByRole('option', { name: 'Retomar card (padrão)' })
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue/preview')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Ver o que será enviado' }))
    expect(await screen.findByText('Você está continuando o card NAC-42.')).toBeInTheDocument()
    expect(screen.getByText(/O pacote de retomada não vai neste texto/)).toBeInTheDocument()
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue/preview')).toEqual([{ prompt_slug: 'retomar' }])
    fireEvent.change(screen.getByRole('combobox', { name: 'Prompt inicial' }), { target: { value: 'nenhum' } })
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue/preview')).toContainEqual({ prompt_slug: 'nenhum' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ocultar o que será enviado' }))
    expect(screen.queryByText('Você está continuando o card NAC-42.')).not.toBeInTheDocument()
  })

  it('sem prompt de handoff padrão, a seleção mostra o texto padrão do Cockpit (o que é enviado)', async () => {
    const fn = mock({ ...base, '/api/prompts': [{ slug: 'a', name: 'Revisar', is_default_handoff: false }], 'POST /api/cards/NAC-42/continue': { ok: true } })
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await screen.findByRole('option', { name: 'Revisar' })
    expect(screen.getByRole('combobox', { name: 'Prompt inicial' })).toHaveValue('')
    expect((screen.getByRole('option', { name: 'Texto padrão do Cockpit' }) as HTMLOptionElement).selected).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Iniciar Claude Code neste card' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')).toHaveLength(1))
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')[0].prompt_slug).toBe('')
  })

  it('envia continue com prompt padrão e mostra o 409 em linha', async () => {
    const fn = mock({ ...base, 'POST /api/cards/NAC-42/continue': { status: 409, body: { error: 'NAC-42 já tem uma sessão viva.' } } })
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await screen.findByRole('option', { name: 'Retomar card (padrão)' })
    fireEvent.click(screen.getByRole('button', { name: 'Iniciar Claude Code neste card' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('NAC-42 já tem uma sessão viva.')
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')).toEqual([{ agent: 'claude', mode: 'terminal', prompt_slug: 'retomar' }])
  })

  it('oferece Forçar mesmo assim após o 409 de sessão viva', async () => {
    const fn = mock({ ...base, 'POST /api/cards/NAC-42/continue': { status: 409, body: { error: 'NAC-42 está com uma sessão viva de Claude Code. Encerre-a ou use forçar.', code: 'live_session' } } })
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await screen.findByRole('option', { name: 'Retomar card (padrão)' })
    fireEvent.click(screen.getByRole('button', { name: 'Iniciar Claude Code neste card' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Forçar mesmo assim' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')).toHaveLength(2))
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')[1]).toMatchObject({ force: true })
  })

  it('Abrir em tem as opções do terminal, sem Padrão da plataforma', async () => {
    mock({ ...base })
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    const sel = await screen.findByLabelText('Abrir em')
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Terminal da plataforma', 'Terminal do sistema (nova janela)', 'Sessão tmux (em breve)'])
    expect(within(sel).getByRole('option', { name: 'Sessão tmux (em breve)' })).toBeDisabled()
    expect(screen.queryByRole('option', { name: /Padrão da plataforma/ })).not.toBeInTheDocument()
  })

  it('começa pelo modo padrão da Configuração e lembra a escolha ao remontar', async () => {
    const fn = mock({ ...base, '/api/settings': { currency: 'USD', brl_rate: 0, launch_mode: 'background' }, 'POST /api/cards/NAC-42/continue': { ok: true } })
    const { unmount } = wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await waitFor(() => expect(screen.getByLabelText('Abrir em')).toHaveValue('background'))
    fireEvent.change(screen.getByLabelText('Abrir em'), { target: { value: 'terminal' } })
    unmount()
    const second = wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await waitFor(() => expect(screen.getByLabelText('Abrir em')).toHaveValue('terminal'))
    await screen.findByRole('option', { name: 'Retomar card (padrão)' })
    fireEvent.change(screen.getByLabelText('Abrir em'), { target: { value: 'background' } })
    fireEvent.click(screen.getByRole('button', { name: 'Iniciar Claude Code neste card' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')).toHaveLength(1))
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')[0]).toMatchObject({ mode: 'background' })
    second.unmount()
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await waitFor(() => expect(screen.getByLabelText('Abrir em')).toHaveValue('background'))
  })

  it('permite escolher nenhum prompt', async () => {
    const fn = mock({ ...base, 'POST /api/cards/NAC-42/continue': { ok: true } })
    wrap(<ContinuePanel cardKey="NAC-42" enabled />)
    await screen.findByRole('option', { name: 'Retomar card (padrão)' })
    fireEvent.change(screen.getByLabelText('Prompt inicial'), { target: { value: 'nenhum' } })
    fireEvent.click(screen.getByRole('button', { name: 'Iniciar Claude Code neste card' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')).toHaveLength(1))
    expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')[0].prompt_slug).toBe('nenhum')
  })

  it('Continuar em segundo plano envia mode=background e mostra o terminal do card', async () => {
    const term = { id: 'tt1', card_key: 'NAC-42', agent: 'claude', origin: 'plataforma', title: '', pid: 1, started_at: '2026-11-05T10:00:00Z', ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 0 }
    const fn = mock({ ...base, '/api/cards/NAC-42': detail, '/api/terminals': [term], 'POST /api/cards/NAC-42/continue': { terminal_id: 'tt1' } })
    wrap(<CardPage />)
    expect(await screen.findByRole('heading', { name: 'Terminal' })).toBeInTheDocument()
    expect(await screen.findByTestId('tv')).toHaveTextContent('tt1 (somente assistir)') // painel do card nunca toma o PTY
    fireEvent.click(await screen.findByRole('button', { name: /Continuar com/ }))
    fireEvent.change(await screen.findByLabelText('Abrir em'), { target: { value: 'background' } })
    fireEvent.click(screen.getByRole('button', { name: /Iniciar Claude Code neste card/ }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/cards/NAC-42/continue')[0]).toMatchObject({ mode: 'background' }))
  })

  it('modo da plataforma que devolve terminal_id foca o painel Terminal', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    const term = { id: 'tt1', card_key: 'NAC-42', agent: 'claude', origin: 'plataforma', title: '', pid: 1, started_at: '2026-11-05T10:00:00Z', ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 0 }
    mock({ ...base, '/api/cards/NAC-42': detail, '/api/terminals': [term], 'POST /api/cards/NAC-42/continue': { terminal_id: 'tt1' } })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('button', { name: /Continuar com/ }))
    fireEvent.click(await screen.findByRole('button', { name: /Iniciar Claude Code neste card/ }))
    expect(await screen.findByText('Agente iniciado em segundo plano — terminal abaixo.')).toBeInTheDocument()
    await waitFor(() => expect(scroll).toHaveBeenCalled())
  })

  it('card project select limited to family', async () => {
    const mk = (id: number, name: string, parent_id: number | null) => ({ id, name, path: `/w/${name}`, capture: true, base_branch: 'main', parent_id })
    const fn = mock({
      ...base, '/api/cards/NAC-42': { ...detail, project_id: 2 },
      '/api/projects': [mk(1, 'loja', null), mk(2, 'web', 1), mk(3, 'api', 1), mk(4, 'outro', null)],
      'PATCH /api/cards/NAC-42': {},
    })
    wrap(<CardPage />)
    const sel = await screen.findByLabelText('Projeto')
    expect(Array.from((sel as HTMLSelectElement).options).map((o) => o.text)).toEqual(['loja', 'loja › web', 'loja › api'])
    fireEvent.change(sel, { target: { value: '3' } })
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([{ project_id: 3 }]))
  })

  it('card project select leaves out pathless groups', async () => {
    const mk = (id: number, name: string, path: string, parent_id: number | null) => ({ id, name, path, capture: true, base_branch: 'main', parent_id, kind: path === '' ? 'group' : 'repo' })
    mock({
      ...base, '/api/cards/NAC-42': { ...detail, project_id: 2 },
      '/api/projects': [mk(1, 'loja', '', null), mk(2, 'web', '/w/web', 1), mk(3, 'api', '/w/api', 1)],
    })
    wrap(<CardPage />)
    const sel = await screen.findByLabelText('Projeto')
    expect(Array.from((sel as HTMLSelectElement).options).map((o) => o.text)).toEqual(['loja › web', 'loja › api'])
  })

  it('group with folder is a valid card target', async () => {
    const mk = (id: number, name: string, path: string, parent_id: number | null, kind: string) => ({ id, name, path, capture: true, base_branch: '', parent_id, kind })
    mock({
      ...base, '/api/cards/NAC-42': { ...detail, project_id: 1 },
      '/api/projects': [mk(1, 'loja', '/w/loja', null, 'group'), mk(2, 'web', '/w/loja/web', 1, 'repo')],
    })
    wrap(<CardPage />)
    const sel = await screen.findByLabelText('Projeto')
    expect(Array.from((sel as HTMLSelectElement).options).map((o) => o.text)).toEqual(['loja', 'loja › web'])
  })
})

describe('CardPage contexto', () => {
  const ctx = { tokens: 620000, model: 'm', window_tokens: 1000000, window_estimated: false, pct: 62, growth_per_turn: 12000, turns_to_limit: 25, at_limit: false, turns_since_compact: 4, compactions: 1, cache_hit_pct: 90, recent_rewrite: null, ttl: '5m', idle_sec: 30, idle_over_ttl: false, top_outputs: [] }
  const live = (key: string) => [{ id: 's1', card_key: key, card_title: 'x', tokens: 620000, window_tokens: 1000000, pct: 62, over80: false, rewrite: false, idle_over_ttl: false }]

  it('mostra o contexto das sessões vivas do card e recomeça limpo', async () => {
    const fn = mock({ ...base, '/api/cards/NAC-42': detail, '/api/context/live': live('NAC-42'), '/api/sessions/s1/context': ctx, 'POST /api/sessions/s1/restart-clean': { ok: true, terminal_id: 't1' } })
    wrap(<CardPage />)
    fireEvent.click(await screen.findByRole('tab', { name: /Sessões & Contexto/ }))
    expect(await screen.findByRole('heading', { name: 'Contexto' })).toBeInTheDocument()
    expect(await screen.findByText('Cache aproveitado')).toBeInTheDocument()
    expect(screen.getByText('62% · 620 mil / 1 milhão')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Recomeçar limpo' }))
    const sec = await screen.findByRole('region', { name: 'Recomeçar limpo' })
    expect(sec).toBeInTheDocument()
    // where_stopped_at é nulo no fixture: o registro está velho e o texto é exigido.
    fireEvent.click(sec.querySelector('button')!)
    await screen.findByText('Terminal novo aberto.')
    expect(bodies(fn, 'POST', '/api/sessions/s1/restart-clean')).toEqual([{ where_stopped: 'Falta store.Delete', mode: 'terminal' }])
  })

  it('sem sessão viva do card, não há seção Contexto', async () => {
    mock({ ...base, '/api/cards/NAC-42': detail, '/api/context/live': live('NAC-99') })
    wrap(<CardPage />)
    await screen.findByRole('heading', { name: 'Onde parei' })
    expect(screen.queryByRole('heading', { name: 'Contexto' })).not.toBeInTheDocument()
  })
})

describe('CardPage plano', () => {
  it('mostra a seção Plano com caminho e tarefas', async () => {
    const plan = { path: 'docs/plan.md', tasks: [
      { n: 1, title: 'API', status: 'concluida', session_id: 's1', updated_at: '2026-11-03T12:00:00Z' },
      { n: 2, title: 'Filtros', status: 'em_revisao', session_id: 's1', updated_at: '2026-11-05T12:00:00Z' },
    ] }
    mock({ ...base, '/api/cards/NAC-42': { ...detail, content: { ...detail.content, plan } } })
    wrap(<CardPage />)
    const sec = await screen.findByRole('region', { name: 'Plano' })
    const path = within(sec).getByText('docs/plan.md')
    expect(path).toHaveClass('mono')
    const row = within(sec).getByText('Filtros').closest('li')!
    expect(row).toHaveTextContent('2')
    expect(row).toHaveTextContent('em revisão')
    expect(row).toHaveTextContent('05/11')
    expect(within(sec).getByText('API').closest('li')).toHaveTextContent('concluída')
  })
  it('sem plano', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...detail, content: { ...detail.content, plan: null } } })
    wrap(<CardPage />)
    expect(await screen.findByText('Sem plano registrado. O agente registra com nobre plan.')).toBeInTheDocument()
  })
})

describe('CardPage · hierarquia', () => {
  const cardsRoute = [
    { key: 'NAC-7', title: 'Plataforma', type: 'epico', column: 'backlog', project_id: 2 },
    { key: 'NAC-8', title: 'Velho', type: 'epico', column: 'concluido', project_id: 1 },
    { key: 'NAC-42', title: 'Migrar autenticação', type: 'tarefa', column: 'revisao', project_id: 1 },
  ]
  const typed = { ...detail, type: 'tarefa', priority: 'media', labels: [], points: null, parent_key: '', parent_title: '', child_cards: null, children: null }

  it('salva tipo, épico, prioridade, labels e pontos pelo PATCH', async () => {
    const fn = mock({ ...base, '/api/cards': cardsRoute, '/api/cards/NAC-42': typed, 'PATCH /api/cards/NAC-42': {} })
    wrap(<CardPage />)
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    expect(screen.queryByRole('option', { name: /NAC-8/ })).toBeNull()
    expect(screen.getByRole('option', { name: 'sem épico' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Tipo'), { target: { value: 'bug' } })
    fireEvent.change(screen.getByLabelText('Épico'), { target: { value: 'NAC-7' } })
    fireEvent.change(screen.getByLabelText('Prioridade'), { target: { value: 'alta' } })
    fireEvent.change(screen.getByLabelText('Labels'), { target: { value: 'api, urgente  web' } })
    fireEvent.change(screen.getByLabelText('Pontos'), { target: { value: '0.5' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar classificação' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([
      { type: 'bug', parent_key: 'NAC-7', priority: 'alta', labels: ['api', 'urgente', 'web'], points: 0.5 },
    ]))
  })

  it('"sem épico" remove o pai e pontos vazios enviam null', async () => {
    const fn = mock({ ...base, '/api/cards': cardsRoute, '/api/cards/NAC-42': { ...typed, parent_key: 'NAC-7', parent_title: 'Plataforma', points: 3 }, 'PATCH /api/cards/NAC-42': {} })
    wrap(<CardPage />)
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    fireEvent.change(screen.getByLabelText('Épico'), { target: { value: '' } })
    fireEvent.change(screen.getByLabelText('Pontos'), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar classificação' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([{ parent_key: '', points: null }]))
  })

  it('pontos inválidos não são enviados e mostram erro', async () => {
    const fn = mock({ ...base, '/api/cards': cardsRoute, '/api/cards/NAC-42': { ...typed, points: 3 }, 'PATCH /api/cards/NAC-42': {} })
    wrap(<CardPage />)
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    for (const v of ['abc', '-1']) {
      fireEvent.change(screen.getByLabelText('Pontos'), { target: { value: v } })
      fireEvent.click(screen.getByRole('button', { name: 'Salvar classificação' }))
      expect(await screen.findByText('points precisa ser um número maior ou igual a zero')).toBeInTheDocument()
    }
    expect(bodies(fn, 'PATCH', '/api/cards/NAC-42')).toEqual([])
  })

  it('mostra o erro do servidor no ErrorLine', async () => {
    mock({ ...base, '/api/cards': cardsRoute, '/api/cards/NAC-42': typed, 'PATCH /api/cards/NAC-42': { status: 409, body: { error: 'só épico pode ser pai' } } })
    wrap(<CardPage />)
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    fireEvent.change(screen.getByLabelText('Prioridade'), { target: { value: 'baixa' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar classificação' }))
    expect(await screen.findByText('só épico pode ser pai')).toBeInTheDocument()
  })

  it('página de épico mostra as filhas, o resumo de custo e Nova filha; sem prontidão', async () => {
    const kid = {
      key: 'NAC-50', title: 'Filha um', type: 'bug', column: 'em_andamento', project_id: 1, agent: 'claude', live: false, manual: true,
      totals: tot({ cost_usd: 1.5 }),
    }
    const epic = {
      ...typed, key: 'NAC-7', type: 'epico', title: 'Plataforma', child_cards: [kid], children: { total: 1, done: 0 },
      totals: tot({ cost_usd: 1 }), children_totals: tot({ cost_usd: 1.5 }), tree_totals: tot({ cost_usd: 2.5 }),
      readiness: { met: 0, total: 0, ready: false, items: [] },
    }
    mock({ ...base, '/api/cards': cardsRoute, '/api/cards/NAC-7': epic })
    wrap(<CardPage />, '/cards/NAC-7')
    const row = (await screen.findByText('Filha um')).closest('tr')!
    expect(within(row).getByText('NAC-50')).toBeInTheDocument()
    expect(within(row).getByText('Bug')).toBeInTheDocument()
    expect(within(row).getByText('portal-api')).toBeInTheDocument()
    expect(within(row).getByText('US$ 1,50')).toBeInTheDocument()
    expect(within(row).getByText('Manual · Em andamento')).toBeInTheDocument()
    expect(screen.getByText(/custo do épico/)).toHaveTextContent(/custo do épico US\$\s1,00 · das filhas US\$\s1,50 · total US\$\s2,50/)
    expect(screen.getByRole('button', { name: 'Nova filha' })).toBeInTheDocument()
    expect(screen.queryByText('Prontidão')).toBeNull()
    expect(screen.queryByLabelText('Épico')).toBeNull()
  })
})

describe('CardPage · âncora (NAC-61)', () => {
  it('com #cont-t rola até o painel Continuar depois que o card carrega', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    mock({ ...base, '/api/cards/NAC-42': { ...detail, live: null } })
    wrap(<CardPage />, '/cards/NAC-42#cont-t')
    const h = await screen.findByRole('heading', { name: 'Continuar com outro agente' })
    await waitFor(() => expect(scroll.mock.contexts).toContain(h))
  })
  it('sem âncora não rola', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    mock({ ...base, '/api/cards/NAC-42': { ...detail, live: null } })
    wrap(<CardPage />)
    await screen.findByRole('heading', { name: 'Onde parei' })
    expect(scroll).not.toHaveBeenCalled()
  })
})

describe('CardPage · arquivar, restaurar e excluir (NAC-168)', () => {
  const idle = { ...detail, live: null, archived_at: null, type: 'tarefa', child_cards: null, children: null }
  const archived = { ...idle, archived_at: '2026-12-08T10:00:00Z' }
  const writes = (fn: ReturnType<typeof mock>) => fn.mock.calls.filter(([, i]) => i?.method && i.method !== 'GET').map(([u, i]) => `${i?.method} ${u}`)
  const wrapBoard = () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    return render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/cards/NAC-42']}>
          <Routes><Route path="/cards/:key" element={<CardPage />} /><Route path="/board" element={<p>tela do board</p>} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
  }

  it('card não arquivado tem Arquivar e Excluir', async () => {
    const fn = mock({ ...base, '/api/cards/NAC-42': idle, 'POST /api/cards/NAC-42/archive': { archived: ['NAC-42'] } })
    wrap(<CardPage />)
    expect(await screen.findByRole('button', { name: 'Excluir' })).toBeInTheDocument()
    expect(screen.queryByText('Este card está arquivado')).toBeNull()
    expect(screen.getByLabelText('Coluna do card')).toBeEnabled()
    expect(screen.getByRole('button', { name: 'nobre resume NAC-42' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Arquivar' }))
    expect(writes(fn)).toEqual([])
    fireEvent.click(within(screen.getByRole('dialog', { name: 'Arquivar NAC-42' })).getByRole('button', { name: 'Arquivar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(writes(fn)).toEqual(['POST /api/cards/NAC-42/archive'])
  })

  it('excluir volta para o Board', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string }) => {
      if (init?.method === 'DELETE') return new Response(null, { status: 204 })
      const r = url === '/api/cards/NAC-42' ? idle : (base as Record<string, unknown>)[url]
      return r === undefined ? new Response('{}', { status: 404 }) : new Response(JSON.stringify(r), { status: 200 })
    }))
    wrapBoard()
    fireEvent.click(await screen.findByRole('button', { name: 'Excluir' }))
    fireEvent.click(screen.getByRole('button', { name: 'Excluir de vez' }))
    expect(await screen.findByText('tela do board')).toBeInTheDocument()
  })

  it('arquivado mostra o aviso e Restaurar, sem continuar nem escrita', async () => {
    const fn = mock({ ...base, '/api/cards/NAC-42': archived, 'POST /api/cards/NAC-42/restore': { restored: ['NAC-42'] } })
    wrap(<CardPage />, '/cards/NAC-42#cont-t')
    expect(await screen.findByText('Este card está arquivado')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Continuar com|painel de execução/ })).toBeNull()
    expect(screen.queryByRole('button', { name: 'nobre resume NAC-42' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Continuar com outro agente' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Aprovar e concluir' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Arquivar' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Excluir' })).toBeNull()
    expect(screen.queryByText(/aguardando sua resposta/)).toBeNull()
    expect(screen.getByRole('button', { name: 'Editar título' })).toBeDisabled()
    expect(screen.getByLabelText('Coluna do card')).toBeDisabled()
    expect(screen.getByLabelText('Pessoa responsável')).toBeDisabled()
    expect(screen.getByLabelText('Prazo do card')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Editar objetivo' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Editar onde parei' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Salvar classificação' })).toBeDisabled()
    expect(screen.getByLabelText('Bloqueado por')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Salvar bloqueio' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Adicionar item' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Responder' })).toBeDisabled()
    // Abas e leitura seguem funcionando.
    const files = screen.getByRole('tab', { name: /Arquivos/ })
    expect(files).toBeEnabled()
    fireEvent.click(files)
    expect(screen.getByRole('button', { name: 'Ver arquivos tocados' })).toBeEnabled()
    const restore = screen.getByRole('button', { name: 'Restaurar' })
    expect(restore).toBeEnabled()
    fireEvent.click(restore)
    await waitFor(() => expect(writes(fn)).toEqual(['POST /api/cards/NAC-42/restore']))
  })

  it('épico arquivado não deixa criar filha', async () => {
    mock({ ...base, '/api/cards/NAC-42': { ...archived, type: 'epico', child_cards: [], children: { total: 0, done: 0 } } })
    wrap(<CardPage />)
    expect(await screen.findByRole('button', { name: 'Nova filha' })).toBeDisabled()
  })
})
