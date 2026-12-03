import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Base } from './Base'

type Reply = unknown
function mock(routes: Record<string, Reply>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{}', { status: 404 })
    if (r && typeof r === 'object' && 'status' in r && 'body' in r) {
      const o = r as { status: number; body: unknown }
      return new Response(JSON.stringify(o.body), { status: o.status })
    }
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => u === url && (i?.method ?? 'GET') === method).map(([, i]) => JSON.parse(i?.body ?? '{}'))

function wrap(at = '/conhecimento/base?projeto=3') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}><Base /></MemoryRouter></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())
const items = async () => within(await screen.findByRole('list', { name: 'Itens da base' })).findAllByRole('listitem')

const at = '2026-12-03T10:42:00Z'
const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }]
const status = {
  agent: 'claude', agent_bin: '/usr/bin/claude', installed: ['claude'], kiro_asks: true,
  connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'ok', since: at },
  last_sweep: null, pages: 312, to_review: 0,
}
const interest = (o: object = {}) => ({
  id: 7, source_id: 1, project_id: null, kind: 'espaco', value: 'ENG', space_key: '', origin: 'base', status: 'ativo',
  title: 'Engenharia', reason: '', page_count: 312, over_limit: 0, last_full_at: at, last_error: '', created_at: at, ...o,
})
const routes = (o: Record<string, Reply> = {}) => ({
  '/api/projects': projects, '/api/knowledge/status': status, '/api/knowledge/interests': [interest()], '/api/knowledge/sweeps': [],
  '/api/knowledge/spaces': [{ key: 'ENG', name: 'Engenharia' }, { key: 'OPS', name: 'Operações' }],
  'POST /api/knowledge/interests': { status: 201, body: interest({ id: 8 }) },
  ...o,
})

describe('Base', () => {
  it('lista o item com tipo, nome, escopo, páginas, limite e erro', async () => {
    mock(routes({
      '/api/knowledge/interests': [
        interest(),
        interest({ id: 9, kind: 'label', value: 'adr', space_key: 'OPS', title: '', project_id: 3, page_count: 2000, over_limit: 150, last_error: 'o Confluence recusou o token' }),
      ],
    }))
    wrap()
    const rows = await items()
    expect(rows[0]).toHaveTextContent('Espaço')
    expect(rows[0]).toHaveTextContent('Engenharia')
    expect(rows[0]).toHaveTextContent('todos os projetos')
    expect(rows[0]).toHaveTextContent('312 páginas')
    expect(rows[1]).toHaveTextContent('Label')
    expect(rows[1]).toHaveTextContent('adr em OPS')
    expect(rows[1]).toHaveTextContent('loja')
    expect(rows[1]).toHaveTextContent('limite: 2.000 de 2.150 páginas')
    expect(rows[1]).toHaveTextContent('o Confluence recusou o token')
  })

  it('adicionar espaço manda o POST com o projeto do filtro', async () => {
    const fn = mock(routes())
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'Adicionar' }))
    const sel = await screen.findByRole('combobox', { name: 'Espaço' })
    await screen.findByRole('option', { name: 'ENG · Engenharia' })
    fireEvent.change(sel, { target: { value: 'ENG' } })
    expect(screen.getByText(/Vale para loja/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar à base' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/knowledge/interests')).toHaveLength(1))
    expect(calls(fn, 'POST', '/api/knowledge/interests')[0]).toMatchObject({ kind: 'espaco', value: 'ENG', project_id: 3 })
  })

  it('depois de adicionar, o formulário fecha sem reler os espaços no Confluence', async () => {
    const fn = mock(routes())
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'Adicionar' }))
    const sel = await screen.findByRole('combobox', { name: 'Espaço' })
    await screen.findByRole('option', { name: 'ENG · Engenharia' })
    fireEvent.change(sel, { target: { value: 'ENG' } })
    const lists = () => fn.mock.calls.filter(([u]) => u === '/api/knowledge/interests').length
    const before = lists()
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar à base' }))
    await waitFor(() => expect(screen.queryByRole('form', { name: 'Adicionar à base' })).not.toBeInTheDocument())
    expect(lists()).toBeGreaterThan(before)
    expect(fn.mock.calls.filter(([u]) => u === '/api/knowledge/spaces')).toHaveLength(1)
  })

  it('sem filtro de projeto, o item vale para todos', async () => {
    const fn = mock(routes())
    wrap('/conhecimento/base')
    fireEvent.click(await screen.findByRole('button', { name: 'Adicionar' }))
    fireEvent.click(screen.getByRole('radio', { name: 'Label' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Label' }), { target: { value: 'adr' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Espaço (opcional)' }), { target: { value: 'ENG' } })
    expect(screen.getByText(/Vale para todos os projetos/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar à base' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/knowledge/interests')).toHaveLength(1))
    expect(calls(fn, 'POST', '/api/knowledge/interests')[0]).toEqual({ kind: 'label', value: 'adr', space_key: 'ENG', project_id: null })
  })

  it('página com as filhas pelo título: busca e escolhe', async () => {
    const fn = mock(routes({ '/api/knowledge/pages?title=Arquitetura': [{ id: '12', title: 'Arquitetura', space_key: 'ENG' }] }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'Adicionar' }))
    fireEvent.click(screen.getByRole('radio', { name: 'Página com as filhas' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Link ou título da página' }), { target: { value: 'Arquitetura' } })
    fireEvent.click(screen.getByRole('button', { name: 'Buscar' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Escolher Arquitetura (ENG)' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/knowledge/interests')).toHaveLength(1))
    expect(calls(fn, 'POST', '/api/knowledge/interests')[0]).toEqual({ kind: 'arvore', value: '12', title: 'Arquitetura', project_id: 3 })
  })

  it('página com as filhas pelo link manda o link', async () => {
    const fn = mock(routes())
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'Adicionar' }))
    fireEvent.click(screen.getByRole('radio', { name: 'Página com as filhas' }))
    const link = 'https://exemplo.atlassian.net/wiki/spaces/ENG/pages/12/Arquitetura'
    fireEvent.change(screen.getByRole('textbox', { name: 'Link ou título da página' }), { target: { value: link } })
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar à base' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/knowledge/interests')).toHaveLength(1))
    expect(calls(fn, 'POST', '/api/knowledge/interests')[0]).toEqual({ kind: 'arvore', link, project_id: 3 })
  })

  it('tirar mostra a contagem do dry_run antes do DELETE', async () => {
    const fn = mock(routes({
      'DELETE /api/knowledge/interests/7?dry_run=1': { pages: 312 },
      'DELETE /api/knowledge/interests/7': { pages: 312 },
    }))
    wrap()
    const row = (await items())[0]
    fireEvent.click(within(row).getByRole('button', { name: 'Tirar Engenharia' }))
    expect(await screen.findByText('312 páginas saem da curadoria')).toBeInTheDocument()
    expect(calls(fn, 'DELETE', '/api/knowledge/interests/7?dry_run=1')).toHaveLength(1)
    expect(calls(fn, 'DELETE', '/api/knowledge/interests/7')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Tirar da base' }))
    await waitFor(() => expect(calls(fn, 'DELETE', '/api/knowledge/interests/7')).toHaveLength(1))
  })

  it('o 400 do link de outro site aparece na ErrorLine', async () => {
    const fn = mock(routes({
      'POST /api/knowledge/interests': { status: 400, body: { error: 'o link não é do site https://exemplo.atlassian.net' } },
    }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'Adicionar' }))
    fireEvent.click(screen.getByRole('radio', { name: 'Colar link' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Link da página' }), { target: { value: 'https://outro.atlassian.net/wiki/spaces/X/pages/5/P' } })
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar à base' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('o link não é do site https://exemplo.atlassian.net')
    expect(calls(fn, 'POST', '/api/knowledge/interests')[0]).toEqual({ link: 'https://outro.atlassian.net/wiki/spaces/X/pages/5/P', project_id: 3 })
  })

  it('Atualizar agora pede a atualização', async () => {
    const fn = mock(routes({ 'POST /api/knowledge/sweeps': { id: 1, scope: '', status: 'rodando', started_at: at, finished_at: null } }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'Atualizar agora' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/knowledge/sweeps')).toHaveLength(1))
  })

  it('Apagar a curadoria fica desabilitado até digitar o site', async () => {
    const fn = mock(routes({ 'DELETE /api/knowledge?confirm=exemplo.atlassian.net': { ok: true } }))
    wrap()
    const box = await screen.findByRole('textbox', { name: 'Digite o site para confirmar' })
    const btn = screen.getByRole('button', { name: 'Apagar a curadoria' })
    await waitFor(() => expect(box).toHaveAttribute('placeholder', 'exemplo.atlassian.net'))
    expect(btn).toBeDisabled()
    fireEvent.change(box, { target: { value: 'exemplo' } })
    expect(btn).toBeDisabled()
    fireEvent.change(box, { target: { value: 'exemplo.atlassian.net' } })
    expect(btn).toBeEnabled()
    fireEvent.click(btn)
    await waitFor(() => expect(calls(fn, 'DELETE', '/api/knowledge?confirm=exemplo.atlassian.net')).toHaveLength(1))
  })

  it('a ajuda diz o que fica na máquina e o que o make uninstall não apaga', async () => {
    mock(routes())
    wrap()
    expect(await screen.findByText(/make uninstall/)).toBeInTheDocument()
    expect(screen.getByText(/confluence\.json/)).toBeInTheDocument()
    expect(screen.getByText(/MCP da Atlassian/)).toBeInTheDocument()
  })
})
