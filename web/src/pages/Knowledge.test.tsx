import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AppRoutes } from '../app/routes'
import { COPIED_MS } from './knowledge/SourceFooter'
import { gets, mockApi as mock } from './knowledge/testutil'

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

const finished = new Date(2026, 11, 3, 10, 42).toISOString()
const status = (o: object = {}) => ({
  agent: 'claude', agent_bin: '/usr/bin/claude', installed: ['claude'], kiro_asks: true,
  connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'ok', since: finished },
  last_sweep: { id: 4, scope: '', status: 'ok', checked: 10, fetched: 2, added: 1, updated: 1, to_review: 0, removed: 0, error: '', started_at: finished, finished_at: finished },
  pages: 1234, to_review: 0, ...o,
})
const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }]
const base = (st: unknown, extra: Record<string, unknown> = {}) => ({
  '/api/health': { ok: true, version: 'v0.6.0' },
  '/api/settings': { demo: false },
  '/api/projects': projects,
  '/api/companies': [],
  '/api/memories': [],
  '/api/memories?project=3': [],
  '/api/knowledge/status': st,
  '/api/knowledge/documents?status=para_revisar': [],
  '/api/knowledge/graph': { nodes: [], edges: [] },
  '/api/knowledge/graph?project=3': { nodes: [], edges: [] },
  '/api/knowledge/repo-folders': [],
  ...extra,
})

describe('Second Brain 2.0', () => {
  it('/memorias leva para /conhecimento/memorias com o filtro', async () => {
    mock({ ...base(status()), '/api/memories/preview?project=3': { block: '', tokens: 0, chosen: 0, left: 0 } })
    renderAt('/memorias?projeto=3')
    await waitFor(() => expect(screen.getByTestId('onde')).toHaveTextContent('/conhecimento/memorias?projeto=3'))
  })

  it('o sub-header mostra as 5 visões com Grafo ativo e contagem do Inbox levando o filtro', async () => {
    mock(base(status({ to_review: 2 }), {
      '/api/knowledge/documents?status=para_revisar': [
        { id: 1, title: 'Doc 1', status: 'para_revisar', review_reason: 'importado', origin: 'file', space_key: '', origins: [], global: true, project_ids: [] },
        { id: 2, title: 'Doc 2', status: 'para_revisar', review_reason: 'importado', origin: 'file', space_key: '', origins: [], global: true, project_ids: [] },
      ],
    }))
    renderAt('/conhecimento?projeto=3')
    const nav = await screen.findByRole('navigation', { name: 'Second Brain' })
    const inbox = await within(nav).findByRole('link', { name: /Inbox\s*2/ })
    expect(inbox).toHaveAttribute('href', '/conhecimento/inbox?projeto=3')
    expect(within(nav).getAllByRole('link').map((a) => a.textContent)).toEqual(['✦ Grafo', 'Explorar', 'Conversar', 'Inbox2', 'Fontes'])
    expect(within(nav).getByRole('link', { name: '✦ Grafo' })).toHaveAttribute('aria-current', 'page')
  })

  it('abre a gaveta global Capturar ao clicar no botão do topo', async () => {
    mock(base(status()))
    renderAt('/conhecimento')
    const btns = await screen.findAllByRole('button', { name: '⬆ Capturar' })
    fireEvent.click(btns[0])
    expect(await screen.findByRole('dialog', { name: 'Capturar no Second Brain' })).toBeInTheDocument()
    expect(screen.getByText('Arraste e solte um arquivo aqui')).toBeInTheDocument()
  })

  it('em Fontes mostra a conexão do Confluence e permite copiar o comando de login', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(async () => {}) }, configurable: true })
    try {
      const fn = mock(base(status({ connection: { site: '', account: '', state: 'sem_credencial', since: null } })))
      renderAt('/conhecimento/fontes')
      expect(await screen.findByText('Confluence: precisa de login')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Copiar' }))
      expect(await screen.findByRole('button', { name: 'Copiado' })).toBeInTheDocument()
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith('nobre conhecimento login')
      act(() => { vi.advanceTimersByTime(COPIED_MS) })
      expect(await screen.findByRole('button', { name: 'Copiar' })).toBeInTheDocument()
      const before = gets(fn, '/api/knowledge/status')
      fireEvent.click(screen.getByRole('button', { name: 'Verificar de novo' }))
      await waitFor(() => expect(gets(fn, '/api/knowledge/status')).toBeGreaterThan(before))
    } finally {
      vi.useRealTimers()
      Reflect.deleteProperty(navigator, 'clipboard')
    }
  })

  it('renderiza o Grafo com nós e alterna entre Órbita Focal e Fluxo & Linhagem', async () => {
    mock(base(status(), {
      '/api/knowledge/graph': {
        nodes: [
          { id: 'doc:1', node_type: 'doc', doc_id: 1, kind: 'adr', title: 'ADR-012 Orquestrador', visibility: 'rag', project_name: 'loja', tokens: 320 },
          { id: 'card:NAC-158', node_type: 'card', card_key: 'NAC-158', title: 'NAC-158', project_name: 'loja' },
        ],
        edges: [{ source: 'doc:1', target: 'card:NAC-158', kind: 'card', label: 'card' }],
      },
    }))
    renderAt('/conhecimento')
    expect(await screen.findByRole('tab', { name: '✦ Órbita Focal' })).toHaveAttribute('aria-selected', 'true')
    fireEvent.click(screen.getByRole('tab', { name: 'Fluxo & Linhagem' }))
    expect(await screen.findByText('ADR-012 Orquestrador')).toBeInTheDocument()
    expect(screen.getByText('NAC-158')).toBeInTheDocument()
  })

  it('em Conversar 2.0 exibe thread, abre Citation Drawer ao clicar em [1] e permite salvar como nota', async () => {
    const thread = {
      id: 7, project_id: null, title: 'Webhooks', agent: 'local', scopes: { kinds: ['adr'] },
      message_count: 2, created_at: finished, updated_at: finished,
    }
    const block = {
      id: 42, document_id: 1, section_n: 1, section_path: 'Decisão', section_anchor: '', ordinal: 1,
      text: 'Usar webhooks assíncronos com fila de retry.', hash: 'h', archived: false,
      doc_title: 'ADR-020 Webhooks', space_key: '', url: '', doc_status: 'verificado', review_reason: '', version: 1, line: '',
    }
    const fn = mock(base(status(), {
      '/api/terminals': [],
      '/api/knowledge/threads': [thread],
      '/api/knowledge/threads/7': {
        thread,
        messages: [
          { id: 1, thread_id: 7, role: 'user', content: 'Como funcionam webhooks?', citations: [], block_ids: [], agent: '', cost: '', status: 'pronta', error: '', created_at: finished },
          { id: 2, thread_id: 7, role: 'assistant', content: 'Usar webhooks assíncronos [1].', citations: [{ n: 1, block_id: 42 }], block_ids: [42], agent: 'local', cost: '0 tokens', status: 'pronta', error: '', created_at: finished },
        ],
        blocks: { 42: block },
      },
      'POST /api/knowledge/documents': { id: 99, title: 'Síntese: Webhooks' },
    }))
    renderAt('/conhecimento/conversar')
    const citeBtn = await screen.findByRole('button', { name: '[1]' })
    fireEvent.click(citeBtn)
    expect(await screen.findByRole('complementary', { name: 'Fonte citada' })).toBeInTheDocument()
    expect(screen.getByText('ADR-020 Webhooks')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '✎ Salvar como Nota' }))
    await waitFor(() => expect(fn.mock.calls.some(([u, o]) => String(u).includes('/api/knowledge/documents') && o?.method === 'POST')).toBe(true))
  })

  it('no Inbox exibe alerta de conflito, auto-conexões e selo de card destilado', async () => {
    const doc = {
      id: 55, title: 'Card NAC-100: Migrar webhooks', status: 'para_revisar', review_reason: 'destilado',
      origin: 'cockpit_card', origin_ref: 'Card NAC-100', doc_kind: 'card', agent_visibility: 'rag',
      space_key: '', origins: [], global: true, project_ids: [], blocks: 1,
      conflict: { doc_id: 10, title: 'ADR-010 Polling', reason: 'Possível mudança/substituição sobre tema já documentado em "ADR-010 Polling"' },
      auto_links: [{ doc_id: 10, title: 'ADR-010 Polling' }],
    }
    mock(base(status({ to_review: 1 }), {
      '/api/knowledge/documents?status=para_revisar': [doc],
      '/api/knowledge/documents/55': { document: doc, blocks: [{ id: 1, section_path: 'Decisões', text: 'Migrar para webhook', archived: false }], pending: [], interests: [] },
    }))
    renderAt('/conhecimento/inbox')
    expect(await screen.findByText('✦ Destilado no nobre done')).toBeInTheDocument()
    expect(screen.getByText(/Conflito detectado com "ADR-010 Polling"/)).toBeInTheDocument()
    expect(screen.getByText('✦ Auto-conexões sugeridas no Grafo')).toBeInTheDocument()
  })
})
