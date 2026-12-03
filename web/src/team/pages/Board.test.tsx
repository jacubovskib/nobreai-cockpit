import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Board } from './Board'
import { ana, beto, card, mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const c1 = card({ id: 1, key: 'PRD-1', column: 'em_andamento', assignee_id: 2, open_questions: 2, open_questions_for_product: 1, dev: { ...card().dev, last_seen: '2026-11-18T09:00:00Z' } })
const c2 = card({ id: 2, key: 'PRD-2', column: 'revisao', title: { ...card().title, value: 'Segundo card' } })

function routes(extra: Record<string, unknown> = {}) {
  return {
    'GET /api/projects': [{ id: 1, name: 'api', repo_url: '', created_at: '' }, { id: 2, name: 'web', repo_url: '', created_at: '' }],
    'GET /api/members': [ana, beto],
    'GET /api/cards': [c1, c2],
    ...extra,
  }
}

describe('Board do time', () => {
  it('custo restrito aparece como aviso, sem valor', async () => {
    mockFetch(routes({ 'GET /api/cards': [card({ dev: { ...card().dev, cost_restricted: true } })] }))
    wrap(<Board />)
    expect(await screen.findByText('custo visível só ao dono e ao admin')).toBeInTheDocument()
    expect(screen.queryByText(/US\$/)).toBeNull()
  })
  it('mostra as cinco colunas na ordem', async () => {
    mockFetch(routes())
    wrap(<Board />)
    await screen.findByText('Segundo card')
    const heads = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)
    expect(heads).toEqual(['Backlog', 'Em andamento', 'Pausado / Handoff', 'Revisão', 'Concluído'])
  })
  it('card mostra chave, título, responsável, notícia e perguntas', async () => {
    mockFetch(routes())
    wrap(<Board />)
    const a1 = await screen.findByRole('article', { name: /PRD-1/ })
    expect(a1).toHaveTextContent('PRD-1')
    expect(a1).toHaveTextContent('Login social')
    expect(a1).toHaveTextContent('Beto')
    expect(a1).not.toHaveTextContent('sem notícia do dev')
    expect(await within(a1).findByText('2 perguntas abertas')).toBeInTheDocument()
    expect(within(a1).getByText('1 espera produto')).toBeInTheDocument()
    const a2 = screen.getByRole('article', { name: /PRD-2/ })
    expect(a2).toHaveTextContent('sem responsável')
    expect(a2).toHaveTextContent('sem notícia do dev')
  })
  it('conta as perguntas só pela listagem, sem buscar cada card', async () => {
    const f = mockFetch(routes())
    wrap(<Board />)
    await screen.findByText('2 perguntas abertas')
    expect(f.mock.calls.map((c) => c[0]).filter((u) => /\/api\/cards\/PRD/.test(String(u)))).toEqual([])
  })
  it('filtros mudam a busca e a URL', async () => {
    const f = mockFetch(routes({ 'GET /api/cards?project=2': [], 'GET /api/cards?project=2&assignee=2': [], 'GET /api/cards?project=2&assignee=2&canceled=1': [] }))
    wrap(<Board />)
    await screen.findByText('Segundo card')
    await userEvent.selectOptions(screen.getByLabelText('Projeto'), '2')
    expect(screen.getByTestId('loc')).toHaveTextContent('/?projeto=2')
    await userEvent.selectOptions(screen.getByLabelText('Responsável'), '2')
    expect(screen.getByTestId('loc')).toHaveTextContent('projeto=2&responsavel=2')
    await userEvent.click(screen.getByLabelText('Cancelados'))
    expect(screen.getByTestId('loc')).toHaveTextContent('cancelados=1')
    const urls = f.mock.calls.map((c) => c[0])
    expect(urls).toContain('/api/cards?project=2&assignee=2&canceled=1')
  })
  it('avisa que o Cockpit do dev ainda não recebe os cards', async () => {
    mockFetch(routes())
    wrap(<Board />)
    expect(await screen.findByRole('note')).toHaveTextContent('a sincronização chega na próxima etapa')
  })
  it('sem notícia há 40 min com ícone e texto', async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-11-18T09:40:00Z') })
    const stale = card({ key: 'PRD-3', column: 'em_andamento', dev: { ...card().dev, last_seen: '2026-11-18T09:00:00Z' } })
    mockFetch(routes({ 'GET /api/cards': [stale], 'GET /api/settings': { name: 'T', key_prefix: 'PRD', stale_after_min: 30 } }))
    wrap(<Board />)
    const a = await screen.findByRole('article', { name: /PRD-3/ })
    expect(await within(a).findByText('Em andamento · sem notícia há 40 min')).toBeInTheDocument()
    expect(within(a).getByText('⚠')).toBeInTheDocument()
    vi.useRealTimers()
  })
  it('notícia recente não mostra aviso', async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-11-18T09:10:00Z') })
    const fresh = card({ key: 'PRD-3', column: 'em_andamento', dev: { ...card().dev, last_seen: '2026-11-18T09:00:00Z' } })
    mockFetch(routes({ 'GET /api/cards': [fresh], 'GET /api/settings': { name: 'T', key_prefix: 'PRD', stale_after_min: 30 } }))
    wrap(<Board />)
    const a = await screen.findByRole('article', { name: /PRD-3/ })
    await within(a).findByText(/notícia do dev em/)
    expect(a).not.toHaveTextContent('sem notícia há')
    vi.useRealTimers()
  })
  it('sessão ao vivo', async () => {
    const recente = { ...card().dev, last_seen: new Date().toISOString() }
    mockFetch(routes({ 'GET /api/cards': [card({ key: 'PRD-4', column: 'em_andamento', live: true, synced: true, dev: recente })] }))
    wrap(<Board />)
    expect(await screen.findByText('● sessão ao vivo')).toBeInTheDocument()
  })
  it('sem sincronização ou sem notícia, não mostra ao vivo', async () => {
    const recente = { ...card().dev, last_seen: new Date().toISOString() }
    const antiga = { ...card().dev, last_seen: new Date(Date.now() - 60 * 60000).toISOString() }
    mockFetch(routes({
      'GET /api/settings': { team_name: 'T', key_prefix: 'PRD', stale_after_min: 10 },
      'GET /api/cards': [
        card({ id: 4, key: 'PRD-4', column: 'em_andamento', live: true, synced: false, dev: recente }),
        card({ id: 5, key: 'PRD-5', column: 'em_andamento', live: true, synced: true, dev: antiga }),
      ],
    }))
    wrap(<Board />)
    await screen.findByRole('article', { name: /PRD-4/ })
    await screen.findByText(/sem notícia há/)
    expect(screen.queryByText('● sessão ao vivo')).not.toBeInTheDocument()
  })
  it('custo', async () => {
    mockFetch(routes({ 'GET /api/cards': [card({ key: 'PRD-5', dev: { ...card().dev, cost_usd: 1.234 } })] }))
    wrap(<Board />)
    expect(await screen.findByText('US$ 1,23')).toBeInTheDocument()
  })
  it('cartão mostra tipo, prioridade, pontos e labels', async () => {
    const a = card({ id: 1, key: 'PRD-1', type: 'historia', priority: 'alta', points: 3, labels: ['ux'] })
    const b = card({ id: 2, key: 'PRD-2', title: { ...card().title, value: 'Outro' } })
    mockFetch(routes({ 'GET /api/cards': [a, b] }))
    wrap(<Board />)
    const art = await screen.findByRole('article', { name: /PRD-1/ })
    for (const t of ['História', 'Alta', '3', 'ux']) expect(within(art).getByText(t)).toBeInTheDocument()
    expect(screen.queryByText('Média')).toBeNull()
  })
  it('item sem projeto aparece no Board dos agentes', async () => {
    const solto = card({ id: 9, key: 'PRD-9', project_id: null, is_item: true, type: 'historia', title: { ...card().title, value: 'Solto' } })
    mockFetch(routes({ 'GET /api/cards': [solto], 'GET /api/cards?project=1': [] }))
    wrap(<Board />)
    const art = await screen.findByRole('article', { name: /PRD-9/ })
    expect(within(screen.getByRole('region', { name: 'Backlog' })).getByRole('article', { name: /PRD-9/ })).toBe(art)
    expect(within(art).queryByText('api')).toBeNull()
    await userEvent.selectOptions(screen.getByLabelText('Projeto'), '1')
    expect(await screen.findAllByText('Nenhum card.')).not.toHaveLength(0)
  })
  it('board mostra chip do item', async () => {
    const impl = card({ id: 3, key: 'PRD-3', story_key: 'TIME-24', local_key: 'NAC-61', owner_member_id: 2, title: { ...card().title, value: 'Fluxo de reset' } })
    mockFetch(routes({ 'GET /api/cards': [impl] }))
    wrap(<Board />)
    const art = await screen.findByRole('article', { name: /PRD-3/ })
    expect(within(art).getByRole('link', { name: 'TIME-24' })).toHaveAttribute('href', '/historia/TIME-24')
    expect(art).toHaveTextContent('de Beto · NAC-61')
    expect(art).not.toHaveTextContent('Claude Code de Beto')
  })
  it('board mostra o agente do dono na chave NAC', async () => {
    const sessao = { agent: 'claude', model: 'opus', started_at: '2026-11-18T09:00:00Z', ended_at: null, duration_s: 60, input: 1, output: 1, cache_read: 0, cache_write: 0, cost_usd: 0 }
    const impl = card({ id: 3, key: 'PRD-3', story_key: 'TIME-24', local_key: 'NAC-61', owner_member_id: 2, dev: { ...card().dev, sessions: [sessao] } })
    mockFetch(routes({ 'GET /api/cards': [impl] }))
    wrap(<Board />)
    expect(await screen.findByRole('article', { name: /PRD-3/ })).toHaveTextContent('Claude Code de Beto · NAC-61')
  })
})
