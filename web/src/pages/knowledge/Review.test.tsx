import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Review } from './Review'
import { bodies, gets, mockApi as mock, reply } from './testutil'

function wrap(at = '/conhecimento/revisar?projeto=3') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}><Review /></MemoryRouter></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

const at = '2026-12-01T10:00:00Z'
const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }]
const url = (id: number) => `https://exemplo.atlassian.net/wiki/spaces/ENG/pages/${id}`
const doc = (o: { id: number } & Record<string, unknown>) => ({
  source_id: 1, external_id: String(o.id), title: 'Arquitetura', space_key: 'ENG', url: url(o.id), version: 7, modified_at: at,
  status: 'para_revisar', review_reason: 'mudou_muito', origin: 'base', ref_version: 7, pending_version: 12, truncated: false,
  gone_at: null, gone_reason: '', fetched_at: at, created_at: at, blocks: 3, origins: ['espaço ENG'], global: true,
  project_ids: [], change_pct: 0, ...o,
})
const block = (id: number, text: string, o: object = {}) => ({
  id, document_id: 20, section_n: 0, section_path: 'Início', section_anchor: '', ordinal: 0, text, hash: `h-${text}`,
  archived: false, doc_title: 'Arquitetura', space_key: 'ENG', url: url(20), doc_status: 'para_revisar', review_reason: 'mudou_muito', version: 7, ...o,
})

const changed = doc({ id: 20 })
const changedDetail = {
  document: { ...changed, change_pct: 40 },
  blocks: [block(201, 'Fica igual.'), block(202, 'Saiu um.', { ordinal: 1 }), block(203, 'Saiu dois.', { ordinal: 2 })],
  // Os blocos da versão pendente não têm id.
  pending: [block(0, 'Fica igual.', { version: 12 }), block(0, 'Entrou um.', { ordinal: 1, version: 12 }), block(0, 'Entrou dois.', { ordinal: 2, version: 12 })],
}
const outside = doc({ id: 21, title: 'Runbook', review_reason: 'fora_da_base', origin: 'busca', ref_version: null, pending_version: null, version: 3, origins: [] })
const outsideDetail = {
  document: outside,
  blocks: [block(211, 'Reinicie o serviço pelo painel.', { document_id: 21, doc_title: 'Runbook', review_reason: 'fora_da_base', version: 3 })],
  pending: [],
}
const removed = doc({ id: 22, title: 'Antiga', status: 'recusado', review_reason: '', pending_version: null })

const routes = (o: Record<string, unknown> = {}) => ({
  '/api/projects': projects,
  '/api/knowledge/documents?status=para_revisar': [changed, outside],
  '/api/knowledge/documents?status=recusado': [removed],
  '/api/knowledge/documents/20': changedDetail,
  '/api/knowledge/documents/21': outsideDetail,
  'POST /api/knowledge/documents/20/review': { ok: true },
  'POST /api/knowledge/documents/21/review': { ok: true },
  'POST /api/knowledge/documents/22/review': { ok: true },
  ...o,
})

const card = (name: string) => screen.findByRole('article', { name })

describe('Revisar', () => {
  it('um cartão por página Para revisar, só com h2 de título de tela', async () => {
    mock(routes())
    wrap()
    expect(screen.getByRole('heading', { level: 2, name: 'Revisar' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { level: 1 })).not.toBeInTheDocument()
    const cards = within(await screen.findByRole('list', { name: 'Páginas para revisar' })).getAllByRole('article')
    expect(cards).toHaveLength(2)
  })

  it('mudou muito: o texto exato, os blocos que saíram e entraram, e as três ações', async () => {
    mock(routes())
    wrap()
    const c = await card('ENG › Arquitetura')
    expect(await within(c).findByText('Mudou muito desde a versão 7 (agora 12): 40% do texto mudou.')).toBeInTheDocument()
    expect(within(within(c).getByRole('list', { name: 'Saíram' })).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Saiu um.', 'Saiu dois.'])
    expect(within(within(c).getByRole('list', { name: 'Entraram' })).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Entrou um.', 'Entrou dois.'])
    expect(c).not.toHaveTextContent('Fica igual.')
    expect(within(c).getByRole('button', { name: 'Aceitar a versão nova' })).toBeInTheDocument()
    expect(within(c).getByRole('button', { name: 'Tirar da curadoria' })).toBeInTheDocument()
    const link = within(c).getByRole('link', { name: 'Abrir no Confluence' })
    expect(link).toHaveAttribute('href', url(20))
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noreferrer')
    expect(within(c).queryByRole('button', { name: 'Aprovar' })).not.toBeInTheDocument()
  })

  it('Aceitar manda a ação com a versão pendente, e Tirar manda tirar', async () => {
    const fn = mock(routes())
    wrap()
    const c = await card('ENG › Arquitetura')
    await within(c).findByText(/Mudou muito desde a versão 7/)
    fireEvent.click(within(c).getByRole('button', { name: 'Aceitar a versão nova' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/documents/20/review')).toHaveLength(1))
    expect(bodies(fn, 'POST', '/api/knowledge/documents/20/review')[0]).toEqual({ action: 'aceitar', expect_version: 12 })
    // O cartão some quando a lista volta: o resultado é anunciado e o foco vai para o título.
    expect(await screen.findByRole('status')).toHaveTextContent('Versão nova aceita; a página voltou a Verificado.')
    expect(screen.getByRole('heading', { level: 2, name: 'Revisar' })).toHaveFocus()
    fireEvent.click(within(c).getByRole('button', { name: 'Tirar da curadoria' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/documents/20/review')).toHaveLength(2))
    expect(bodies(fn, 'POST', '/api/knowledge/documents/20/review')[1]).toMatchObject({ action: 'tirar' })
  })

  it('a página que mudou de novo dá a linha do 409 e relê', async () => {
    const msg = 'a página mudou desde que você a abriu; abra de novo antes de decidir'
    const fn = mock(routes({ 'POST /api/knowledge/documents/20/review': reply(409, { error: msg }) }))
    wrap()
    const c = await card('ENG › Arquitetura')
    await within(c).findByText(/Mudou muito desde a versão 7/)
    const before = gets(fn, '/api/knowledge/documents/20')
    fireEvent.click(within(c).getByRole('button', { name: 'Aceitar a versão nova' }))
    // A tela relê sozinha: a linha não manda abrir de novo.
    expect(await within(c).findByRole('alert')).toHaveTextContent('A página mudou enquanto você decidia; a tela já mostra a versão nova.')
    expect(c).not.toHaveTextContent(msg)
    await waitFor(() => expect(gets(fn, '/api/knowledge/documents/20')).toBeGreaterThan(before))
  })

  it('fora da base: o motivo, os blocos, Aprovar e Recusar', async () => {
    const fn = mock(routes())
    wrap()
    const c = await card('ENG › Runbook')
    expect(within(c).getByText('Veio de uma busca no Confluence, fora da sua base.')).toBeInTheDocument()
    expect(await within(c).findByText('Reinicie o serviço pelo painel.')).toBeInTheDocument()
    expect(within(c).queryByRole('button', { name: 'Aceitar a versão nova' })).not.toBeInTheDocument()
    fireEvent.click(within(c).getByRole('button', { name: 'Aprovar' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/documents/21/review')).toHaveLength(1))
    expect(bodies(fn, 'POST', '/api/knowledge/documents/21/review')[0]).toEqual({ action: 'aprovar', expect_version: 3 })
    fireEvent.click(within(c).getByRole('button', { name: 'Recusar' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/documents/21/review')).toHaveLength(2))
    expect(bodies(fn, 'POST', '/api/knowledge/documents/21/review')[1]).toEqual({ action: 'recusar', expect_version: 3 })
  })

  it('Tiradas lista as recusadas, e Desfazer manda desfazer', async () => {
    const fn = mock(routes())
    wrap()
    const list = await screen.findByRole('list', { name: 'Tiradas' })
    const row = (await within(list).findAllByRole('listitem'))[0]
    expect(row).toHaveTextContent('ENG › Antiga')
    fireEvent.click(within(row).getByRole('button', { name: 'Desfazer' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/documents/22/review')).toEqual([{ action: 'desfazer', expect_version: 7 }]))
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('A página volta na próxima atualização da curadoria.'))
    expect(screen.getByRole('heading', { level: 2, name: 'Revisar' })).toHaveFocus()
  })

  it('Desfazer numa página que veio de uma busca não promete a próxima atualização', async () => {
    mock(routes({ '/api/knowledge/documents?status=recusado': [{ ...removed, origin: 'busca', origins: [] }] }))
    wrap()
    const row = (await within(await screen.findByRole('list', { name: 'Tiradas' })).findAllByRole('listitem'))[0]
    fireEvent.click(within(row).getByRole('button', { name: 'Desfazer' }))
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('A página saiu das Tiradas; ela volta se uma pergunta a achar de novo no Confluence.'))
  })

  it('Desfazer numa página de busca que a base passou a cobrir promete a próxima atualização', async () => {
    mock(routes({ '/api/knowledge/documents?status=recusado': [{ ...removed, origin: 'busca', origins: ['espaço ENG'] }] }))
    wrap()
    const row = (await within(await screen.findByRole('list', { name: 'Tiradas' })).findAllByRole('listitem'))[0]
    fireEvent.click(within(row).getByRole('button', { name: 'Desfazer' }))
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('A página volta na próxima atualização da curadoria.'))
  })

  it('só o título mudou: a frase do título, sem 0% do texto', async () => {
    mock(routes({ '/api/knowledge/documents/20': { ...changedDetail, document: { ...changed, change_pct: 0 } } }))
    wrap()
    const c = await card('ENG › Arquitetura')
    expect(await within(c).findByText('O título mudou desde a versão 7 (agora 12).')).toBeInTheDocument()
    expect(c).not.toHaveTextContent('% do texto mudou')
    expect(within(c).getByRole('button', { name: 'Aceitar a versão nova' })).toBeInTheDocument()
  })

  it('sem nada para revisar', async () => {
    mock(routes({ '/api/knowledge/documents?status=para_revisar': [], '/api/knowledge/documents?status=recusado': [] }))
    wrap()
    expect(await screen.findByText('Nada para revisar.')).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Tiradas' })).not.toBeInTheDocument()
  })

  it('?doc= rola até o cartão da página e põe o foco no título dele, uma vez só', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    mock(routes())
    wrap('/conhecimento/revisar?doc=21&projeto=3')
    const heading = await screen.findByRole('heading', { level: 3, name: 'ENG › Runbook' })
    await waitFor(() => expect(heading).toHaveFocus())
    expect(scroll).toHaveBeenCalledTimes(1)
    // Uma releitura não puxa o foco de volta.
    heading.blur()
    fireEvent.click(within(await card('ENG › Arquitetura')).getByRole('button', { name: 'Tirar da curadoria' }))
    expect(await screen.findByText('Página tirada da curadoria.')).toBeInTheDocument()
    expect(heading).not.toHaveFocus()
    expect(scroll).toHaveBeenCalledTimes(1)
    Reflect.deleteProperty(Element.prototype, 'scrollIntoView')
  })
})
