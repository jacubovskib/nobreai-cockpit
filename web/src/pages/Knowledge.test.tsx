import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AppRoutes } from '../app/routes'
import { COPIED_MS } from './knowledge/SourceFooter'
import { gets, mockApi as mock, reply } from './knowledge/testutil'

function Where() {
  const loc = useLocation()
  return <div data-testid="onde">{loc.pathname + loc.search}</div>
}

function renderAt(path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}><AppRoutes /><Where /></MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

// 10:42 no fuso de quem roda o teste: a tela mostra a hora local.
const finished = new Date(2026, 11, 3, 10, 42).toISOString()
const status = (o: object = {}) => ({
  agent: 'claude', agent_bin: '/usr/bin/claude', installed: ['claude'], kiro_asks: true,
  connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'ok', since: finished },
  last_sweep: { id: 4, scope: '', status: 'ok', checked: 10, fetched: 2, added: 1, updated: 1, to_review: 0, removed: 0, error: '', started_at: finished, finished_at: finished },
  pages: 1234, to_review: 0, ...o,
})
const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }]
const base = (st: unknown) => ({
  '/api/health': { ok: true, version: 'v0.1.0' }, '/api/settings': { demo: false }, '/api/projects': projects,
  '/api/knowledge/status': st,
})

describe('Second Brain', () => {
  it('/memorias leva para /conhecimento/memorias com o filtro', async () => {
    mock({ ...base(status()), '/api/memories?project=3': [], '/api/memories/preview?project=3': { block: '', tokens: 0, chosen: 0, left: 0 } })
    renderAt('/memorias?projeto=3')
    await waitFor(() => expect(screen.getByTestId('onde')).toHaveTextContent('/conhecimento/memorias?projeto=3'))
  })

  it('o trilho mostra Revisar com a contagem e leva o filtro', async () => {
    mock(base(status({ to_review: 2 })))
    renderAt('/conhecimento?projeto=3')
    const rail = await screen.findByRole('navigation', { name: 'Second Brain' })
    const rev = await within(rail).findByRole('link', { name: 'Revisar 2' })
    expect(rev).toHaveAttribute('href', '/conhecimento/revisar?projeto=3')
    expect(within(rail).getAllByRole('link').map((a) => a.textContent)).toEqual(['Pergunte', 'Curadoria', 'Base', 'Revisar 2', 'Memórias'])
    expect(within(rail).getByRole('link', { name: 'Pergunte' })).toHaveAttribute('aria-current', 'page')
  })

  it('Revisar sem número quando não há nada para revisar', async () => {
    mock(base(status()))
    renderAt('/conhecimento')
    const rail = await screen.findByRole('navigation', { name: 'Second Brain' })
    expect(await within(rail).findByRole('link', { name: 'Revisar' })).toBeInTheDocument()
  })

  it('o pé mostra a fonte conectada', async () => {
    mock(base(status()))
    renderAt('/conhecimento')
    expect(await screen.findByText('Confluence · pela API · atualizado às 10:42 · 1.234 páginas')).toBeInTheDocument()
  })

  it('o pé mostra sem conexão desde', async () => {
    mock(base(status({ connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'sem_conexao', since: finished } })))
    renderAt('/conhecimento')
    expect(await screen.findByText('Confluence: sem conexão desde 10:42')).toBeInTheDocument()
  })

  it('o pé mostra a faixa de login com o comando e Verificar de novo', async () => {
    const fn = mock(base(status({ connection: { site: '', account: '', state: 'sem_credencial', since: null } })))
    renderAt('/conhecimento')
    expect(await screen.findByText('Confluence: precisa de login')).toBeInTheDocument()
    expect(screen.getByText('nobre conhecimento login')).toBeInTheDocument()
    const n = () => gets(fn, '/api/knowledge/status')
    const before = n()
    fireEvent.click(screen.getByRole('button', { name: 'Verificar de novo' }))
    await waitFor(() => expect(n()).toBeGreaterThan(before))
  })

  describe('copiar o comando de login', () => {
    const noCreds = () => base(status({ connection: { site: '', account: '', state: 'sem_credencial', since: null } }))
    const clip = (writeText: () => Promise<void>) =>
      Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(writeText) }, configurable: true })
    afterEach(() => {
      vi.useRealTimers()
      Reflect.deleteProperty(navigator, 'clipboard')
    })

    it('copia, anuncia e volta a "Copiar" depois de 2 s', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      clip(async () => {})
      mock(noCreds())
      renderAt('/conhecimento')
      fireEvent.click(await screen.findByRole('button', { name: 'Copiar' }))
      expect(await screen.findByRole('button', { name: 'Copiado' })).toBeInTheDocument()
      expect(screen.getByText('Comando copiado.')).toHaveAttribute('role', 'status')
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith('nobre conhecimento login')
      act(() => { vi.advanceTimersByTime(COPIED_MS) })
      expect(await screen.findByRole('button', { name: 'Copiar' })).toBeInTheDocument()
      expect(screen.queryByText('Comando copiado.')).not.toBeInTheDocument()
    })

    it('sem a área de transferência, diz para digitar', async () => {
      clip(async () => { throw new Error('negado') })
      mock(noCreds())
      renderAt('/conhecimento')
      fireEvent.click(await screen.findByRole('button', { name: 'Copiar' }))
      expect(await screen.findByText('Não foi possível copiar; digite o comando no terminal.')).toHaveAttribute('role', 'status')
      expect(screen.getByRole('button', { name: 'Copiar' })).toBeInTheDocument()
    })
  })

  it('token recusado também pede login', async () => {
    mock(base(status({ connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'token_recusado', since: finished } })))
    renderAt('/conhecimento')
    expect(await screen.findByText('Confluence: precisa de login')).toBeInTheDocument()
  })

  it('o 503 mostra que o daemon não tem o Second Brain', async () => {
    mock(base(reply(503, { error: 'o Second Brain não está disponível neste daemon' })))
    renderAt('/conhecimento')
    expect(await screen.findByText('O Second Brain não está disponível neste daemon.')).toBeInTheDocument()
  })

  it('outro erro do estado (arquivo aberto) mostra a mensagem do daemon', async () => {
    mock(base(reply(412, { error: 'confluence.json com permissão aberta; rode chmod 600 /c/confluence.json' })))
    renderAt('/conhecimento')
    expect(await screen.findByText(/rode chmod 600 \/c\/confluence\.json/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Verificar de novo' })).toBeInTheDocument()
  })

  it('nenhum texto da página diz "varredura"', async () => {
    const sweep = { id: 9, scope: '7', status: 'parcial', checked: 500, fetched: 500, added: 3, updated: 2, to_review: 1, removed: 0, error: 'o Confluence pediu para esperar', started_at: finished, finished_at: finished }
    mock({
      ...base(status({ to_review: 1, last_sweep: { ...sweep, status: 'rodando', finished_at: null } })),
      '/api/knowledge/interests': [{ id: 7, source_id: 1, project_id: null, kind: 'espaco', value: 'ENG', space_key: '', origin: 'base', status: 'ativo', title: 'Engenharia', reason: '', page_count: 2000, over_limit: 40, last_full_at: finished, last_error: 'erro x', created_at: finished }],
      '/api/knowledge/sweeps': [sweep, { ...sweep, id: 8, scope: '', status: 'erro' }],
    })
    renderAt('/conhecimento/base')
    expect(await screen.findByText('Engenharia')).toBeInTheDocument()
    fireEvent.click(screen.getByText(/Registro das/))
    expect(await screen.findAllByText(/o Confluence pediu para esperar/)).not.toHaveLength(0)
    expect(document.body.textContent).not.toMatch(/varredura/i)
  })
})
