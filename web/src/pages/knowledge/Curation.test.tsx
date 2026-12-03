import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Curation } from './Curation'
import { packIds, resetPack } from './packStore'
import { bodies, gets, mockApi as mock } from './testutil'

function wrap(at = '/conhecimento/curadoria') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}><Curation /></MemoryRouter></QueryClientProvider>)
}
afterEach(() => { vi.unstubAllGlobals(); resetPack() })

// 10:00 no fuso de quem roda o teste: a tela mostra a data local.
const at = new Date(2026, 11, 1, 10, 0).toISOString()
const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }]
const status = {
  agent: 'claude', agent_bin: '/usr/bin/claude', installed: ['claude'], kiro_asks: true,
  connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'ok', since: at },
  last_sweep: null, pages: 2, to_review: 0,
}
const url = 'https://exemplo.atlassian.net/wiki/spaces/ENG/pages/12'
const doc = (o: object = {}) => ({
  id: 12, source_id: 1, external_id: '12', title: 'Arquitetura', space_key: 'ENG', url, version: 7, modified_at: at,
  status: 'verificado', review_reason: '', origin: 'base', ref_version: 7, pending_version: null, truncated: false,
  gone_at: null, gone_reason: '', fetched_at: at, created_at: at, blocks: 3, origins: ['espaço ENG'], global: true,
  project_ids: [], change_pct: 0, ...o,
})
const block = (o: object = {}) => ({
  id: 101, document_id: 12, section_n: 0, section_path: 'Início', section_anchor: '', ordinal: 0, text: 'O serviço roda em três regiões.',
  hash: 'h101', archived: false, doc_title: 'Arquitetura', space_key: 'ENG', url, doc_status: 'verificado', review_reason: '', version: 7, ...o,
})
const detail = (d: object, blocks: object[]) => ({ document: d, blocks, pending: [] })
const routes = (o: Record<string, unknown> = {}) => ({
  '/api/projects': projects, '/api/knowledge/status': status,
  '/api/knowledge/documents?status=verificado': [doc(), doc({ id: 13, title: 'Deploy', origins: ['link colado'], version: 2 })],
  ...o,
})

const docList = () => screen.findByRole('list', { name: 'Documentos' })

describe('Curadoria', () => {
  it('mostra a fonte e cada página com selo, espaço › página, origem, versão, data e link', async () => {
    mock(routes())
    wrap()
    expect(screen.getByRole('heading', { level: 2, name: 'Curadoria' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { level: 1 })).not.toBeInTheDocument()
    expect(await screen.findByText('Confluence · exemplo.atlassian.net')).toBeInTheDocument()
    const rows = within(await docList()).getAllByRole('listitem')
    expect(rows).toHaveLength(2)
    expect(rows[0]).toHaveTextContent('CONF')
    expect(within(rows[0]).getByRole('button', { name: 'ENG › Arquitetura' })).toBeInTheDocument()
    expect(rows[0]).toHaveTextContent('da sua base: espaço ENG')
    expect(rows[0]).toHaveTextContent('versão 7')
    expect(rows[0]).toHaveTextContent('modificada em 01/12/2026')
    expect(rows[1]).toHaveTextContent('link colado')
    expect(rows[1]).not.toHaveTextContent('da sua base: link colado')
    const link = within(rows[0]).getByRole('link', { name: 'Abrir no Confluence' })
    expect(link).toHaveAttribute('href', url)
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noreferrer')
  })

  it('o filtro e a busca mudam a query', async () => {
    const fn = mock(routes({
      '/api/knowledge/documents?status=para_revisar': [],
      '/api/knowledge/documents?status=para_revisar&q=arq': [doc({ status: 'para_revisar', review_reason: 'mudou_muito' })],
      '/api/knowledge/documents?status=sumiu': [],
    }))
    wrap()
    const group = screen.getByRole('group', { name: 'Estado' })
    expect(within(group).getAllByRole('button').map((b) => b.textContent)).toEqual(['Verificado', 'Para revisar', 'Sumiu da origem'])
    expect(within(group).getByRole('button', { name: 'Verificado' })).toHaveAttribute('aria-pressed', 'true')
    await docList()
    fireEvent.click(within(group).getByRole('button', { name: 'Para revisar' }))
    await waitFor(() => expect(gets(fn, '/api/knowledge/documents?status=para_revisar')).toBe(1))
    expect(within(group).getByRole('button', { name: 'Para revisar' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar página' }), { target: { value: 'arq' } })
    await waitFor(() => expect(gets(fn, '/api/knowledge/documents?status=para_revisar&q=arq')).toBe(1))
    expect(await screen.findByRole('button', { name: 'ENG › Arquitetura' })).toBeInTheDocument()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar página' }), { target: { value: '' } })
    fireEvent.click(within(group).getByRole('button', { name: 'Sumiu da origem' }))
    await waitFor(() => expect(gets(fn, '/api/knowledge/documents?status=sumiu')).toBe(1))
  })

  it('a busca não troca a lista por Carregando a cada tecla', async () => {
    mock(routes({ '/api/knowledge/documents?status=verificado&q=arq': [doc()] }))
    wrap()
    await docList()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar página' }), { target: { value: 'arq' } })
    expect(screen.queryByText('Carregando…')).not.toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Documentos' })).toBeInTheDocument()
    await waitFor(() => expect(within(screen.getByRole('list', { name: 'Documentos' })).getAllByRole('listitem')).toHaveLength(1))
  })

  it('só abre link http ou https; fora disso, texto', async () => {
    mock(routes({
      '/api/knowledge/documents?status=verificado': [doc({ url: '' }), doc({ id: 13, title: 'Deploy', url: 'javascript:alert(1)' })],
    }))
    wrap()
    const rows = within(await docList()).getAllByRole('listitem')
    for (const r of rows) {
      expect(within(r).queryByRole('link')).not.toBeInTheDocument()
      expect(r).toHaveTextContent('sem link do Confluence')
    }
  })

  it('o filtro de projeto do topo entra na query', async () => {
    const fn = mock(routes({ '/api/knowledge/documents?status=verificado&project=3': [doc()] }))
    wrap('/conhecimento/curadoria?projeto=3')
    await waitFor(() => expect(gets(fn, '/api/knowledge/documents?status=verificado&project=3')).toBe(1))
  })

  it('página sumida mostra o motivo, e cortada mostra o aviso', async () => {
    mock(routes({
      '/api/knowledge/documents?status=sumiu': [
        doc({ status: 'sumiu', gone_reason: 'nao_existe', gone_at: at }),
        doc({ id: 13, title: 'Segredos', status: 'sumiu', gone_reason: 'sem_permissao', gone_at: at, truncated: true }),
      ],
    }))
    wrap()
    fireEvent.click(screen.getByRole('button', { name: 'Sumiu da origem' }))
    const rows = await within(await docList()).findAllByRole('listitem')
    expect(rows[0]).toHaveTextContent('Sumiu da origem: a página não existe mais')
    expect(rows[1]).toHaveTextContent('Sumiu da origem: sem permissão para ler')
    expect(rows[1]).toHaveTextContent('Página cortada em 300 KB de texto.')
    expect(rows[0]).not.toHaveTextContent('Página cortada')
  })

  it('abrir a página agrupa os blocos por seção, com o link da âncora', async () => {
    mock(routes({
      '/api/knowledge/documents/12': detail(doc({ truncated: true }), [
        block(),
        block({ id: 102, section_n: 1, section_path: 'Arquitetura › Limites', section_anchor: 'Limites', ordinal: 0, text: 'Até 500 pedidos por segundo.' }),
        block({ id: 103, section_n: 1, section_path: 'Arquitetura › Limites', section_anchor: 'Limites', ordinal: 1, text: 'Sem fila entre as regiões.' }),
      ]),
    }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'ENG › Arquitetura' }))
    const limits = await screen.findByRole('region', { name: 'Arquitetura › Limites' })
    const items = within(limits).getAllByRole('listitem')
    expect(items).toHaveLength(2)
    expect(items[0]).toHaveTextContent('Até 500 pedidos por segundo.')
    expect(within(items[0]).getByRole('link', { name: 'Abrir no Confluence' })).toHaveAttribute('href', `${url}#Limites`)
    const start = screen.getByRole('region', { name: 'Início' })
    expect(within(start).getByRole('link', { name: 'Abrir no Confluence' })).toHaveAttribute('href', url)
    expect(within(start).getByRole('link', { name: 'Abrir no Confluence' })).toHaveAttribute('rel', 'noreferrer')
    expect(screen.getByText('Página cortada em 300 KB de texto.')).toBeInTheDocument()
    // O botão que abriu sumiu com a lista: o foco vai para o título da página.
    expect(screen.getByRole('heading', { level: 3, name: 'ENG › Arquitetura' })).toHaveFocus()
    // Voltar à lista pelo caminho (Fonte): o foco volta para a página aberta.
    fireEvent.click(screen.getByRole('button', { name: 'Confluence · exemplo.atlassian.net' }))
    expect(await screen.findByRole('button', { name: 'ENG › Arquitetura' })).toHaveFocus()
  })

  it('Pôr no pacote só em bloco Verificado e não arquivado', async () => {
    mock(routes({
      '/api/knowledge/documents/12': detail(doc(), [block(), block({ id: 102, ordinal: 1, archived: true, text: 'Rodapé.' })]),
      '/api/knowledge/documents?status=para_revisar': [doc({ id: 14, title: 'Operação', status: 'para_revisar', review_reason: 'mudou_muito' })],
      '/api/knowledge/documents/14': detail(doc({ id: 14, title: 'Operação', status: 'para_revisar', review_reason: 'mudou_muito' }), [
        block({ id: 140, document_id: 14, doc_status: 'para_revisar', review_reason: 'mudou_muito' }),
      ]),
    }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'ENG › Arquitetura' }))
    const items = within(await screen.findByRole('region', { name: 'Início' })).getAllByRole('listitem')
    expect(within(items[1]).queryByRole('button', { name: 'Pôr no pacote' })).not.toBeInTheDocument()
    expect(items[1]).toHaveTextContent('Arquivado')
    fireEvent.click(within(items[0]).getByRole('button', { name: 'Pôr no pacote' }))
    expect(packIds()).toEqual([101])
    expect(within(items[0]).getByRole('button', { name: 'No pacote' })).toBeDisabled()
    // O pacote fica no Pergunte: a linha anuncia e leva até lá.
    const note = within(items[0]).getByRole('status')
    expect(note).toHaveTextContent('Bloco no pacote. O pacote fica no Pergunte.')
    expect(within(note).getByRole('link', { name: 'Pergunte' })).toHaveAttribute('href', expect.stringMatching(/^\/conhecimento(\?|$)/))

    // Para revisar: sem Pôr no pacote.
    fireEvent.click(screen.getByRole('button', { name: 'Confluence · exemplo.atlassian.net' }))
    fireEvent.click(screen.getByRole('button', { name: 'Para revisar' }))
    fireEvent.click(await screen.findByRole('button', { name: 'ENG › Operação' }))
    const review = within(await screen.findByRole('region', { name: 'Início' })).getAllByRole('listitem')
    expect(review[0]).toHaveTextContent('O serviço roda em três regiões.')
    expect(within(review[0]).queryByRole('button', { name: 'Pôr no pacote' })).not.toBeInTheDocument()
    expect(within(review[0]).getByRole('button', { name: 'Arquivar' })).toBeInTheDocument()
  })

  it('Arquivar manda o PATCH e relê a página', async () => {
    const fn = mock(routes({
      '/api/knowledge/documents/12': detail(doc(), [block()]),
      'PATCH /api/knowledge/blocks/101': { ok: true },
    }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'ENG › Arquitetura' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Arquivar' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/knowledge/blocks/101')).toEqual([{ archived: true }]))
    await waitFor(() => expect(gets(fn, '/api/knowledge/documents/12')).toBe(2))
  })

  it('bloco arquivado pode voltar', async () => {
    const fn = mock(routes({
      '/api/knowledge/documents/12': detail(doc(), [block({ archived: true })]),
      'PATCH /api/knowledge/blocks/101': { ok: true },
    }))
    wrap()
    fireEvent.click(await screen.findByRole('button', { name: 'ENG › Arquitetura' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Desarquivar' }))
    await waitFor(() => expect(bodies(fn, 'PATCH', '/api/knowledge/blocks/101')).toEqual([{ archived: false }]))
  })
})
