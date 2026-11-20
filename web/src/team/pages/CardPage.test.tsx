import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { CardPage } from './CardPage'
import { ana, beto, card, field, mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const ui = <Routes><Route path="/card/:key" element={<CardPage />} /></Routes>
const q = (o: object) => ({
  id: 7, card_id: 1, author_id: 2, text: 'Qual provedor?', origin: 'web', asked_by_side: 'dev', addressed_to: 'product',
  created_at: '2026-11-18T10:00:00Z', answer: '', answered_by: null, answered_at: null, answer_origin: '', ...o,
})
const detail = (c = card(), questions: object[] = [], changes: object[] = []) => ({
  card: c, questions, changes, members_by_id: { '1': ana, '2': beto },
})
const base = (extra: Record<string, unknown> = {}) => ({
  'GET /api/members': [ana, beto],
  'GET /api/projects': [{ id: 1, name: 'api', repo_url: '', created_at: '' }],
  'GET /api/cards/PRD-1': detail(),
  ...extra,
})
const bodies = (f: ReturnType<typeof mockFetch>, method: string) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === method)
    .map((c) => JSON.parse((c[1] as RequestInit).body as string))

describe('CardPage', () => {
  it('salva só o campo alterado', async () => {
    const f = mockFetch(base({ 'PATCH /api/cards/PRD-1': { card: card(), changes: [] } }))
    wrap(ui, '/card/PRD-1')
    const goal = await screen.findByLabelText('Objetivo')
    await userEvent.clear(goal)
    await userEvent.type(goal, 'Novo objetivo')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar objetivo' }))
    await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ goal: 'Novo objetivo' }]))
  })
  it('mostra o erro do servidor ao salvar', async () => {
    mockFetch(base({ 'PATCH /api/cards/PRD-1': () => ({ status: 400, body: { error: 'o título deve ter no máximo 200 caracteres' } }) }))
    wrap(ui, '/card/PRD-1')
    const t = await screen.findByLabelText('Título')
    await userEvent.type(t, 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar título' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('o título deve ter no máximo 200 caracteres')
  })
  it('responsável num select com os membros', async () => {
    const f = mockFetch(base({ 'PATCH /api/cards/PRD-1': { card: card(), changes: [] } }))
    wrap(ui, '/card/PRD-1')
    const sel = await screen.findByLabelText('Responsável')
    await waitFor(() => expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['sem responsável', 'Ana', 'Beto']))
    await userEvent.selectOptions(sel, '2')
    await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ assignee_id: 2 }]))
  })
  it('seção do dev é somente leitura e vazia', async () => {
    mockFetch(base())
    wrap(ui, '/card/PRD-1')
    expect(await screen.findByText('ainda sem notícia do Cockpit do dev')).toBeInTheDocument()
  })
  it('perguntar ao dev e responder', async () => {
    const f = mockFetch(base({
      'GET /api/cards/PRD-1': detail(card(), [q({})]),
      'POST /api/cards/PRD-1/questions': { id: 8 },
      'POST /api/questions/7/answer': { id: 7 },
    }))
    wrap(ui, '/card/PRD-1')
    expect(await screen.findByText('Qual provedor?')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Nova pergunta'), 'E o logout?')
    await userEvent.click(screen.getByRole('button', { name: 'Perguntar ao dev' }))
    await waitFor(() => expect(bodies(f, 'POST')).toContainEqual({ text: 'E o logout?', addressed_to: 'dev' }))
    await userEvent.click(screen.getByRole('button', { name: 'Responder' }))
    await userEvent.type(screen.getByLabelText('Resposta'), 'Google')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar resposta' }))
    await waitFor(() => expect(bodies(f, 'POST')).toContainEqual({ answer: 'Google' }))
  })
  it('em Revisão: aprovar, e devolver exige o motivo', async () => {
    const rev = card({ column: 'revisao' })
    const f = mockFetch(base({
      'GET /api/cards/PRD-1': detail(rev),
      'POST /api/cards/PRD-1/return': { card: rev, question: {} },
      'POST /api/cards/PRD-1/approve': rev,
    }))
    wrap(ui, '/card/PRD-1')
    expect(await screen.findByRole('button', { name: 'Aprovar' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Devolver' }))
    await userEvent.click(screen.getByRole('button', { name: 'Enviar devolução' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('explique por que está devolvendo')
    expect(bodies(f, 'POST')).toEqual([])
    await userEvent.type(screen.getByLabelText('Motivo'), 'falta teste')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar devolução' }))
    await waitFor(() => expect(bodies(f, 'POST')).toEqual([{ question: 'falta teste' }]))
  })
  it('fora de Revisão não mostra Aprovar nem Devolver', async () => {
    mockFetch(base())
    wrap(ui, '/card/PRD-1')
    await screen.findByLabelText('Título')
    expect(screen.queryByRole('button', { name: 'Aprovar' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Devolver' })).toBeNull()
  })
  it('copia o markdown', async () => {
    const writeText = vi.fn(async () => {})
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    mockFetch(base({ 'GET /api/cards/PRD-1/markdown': () => ({ text: '# PRD-1\n<b>x</b>' }) }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Copiar como markdown' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('# PRD-1\n<b>x</b>'))
    expect(await screen.findByText('Copiado')).toBeInTheDocument()
  })
  it('sem área de transferência mostra aviso e o texto', async () => {
    vi.stubGlobal('navigator', {})
    mockFetch(base({ 'GET /api/cards/PRD-1/markdown': () => ({ text: '# PRD-1' }) }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Copiar como markdown' }))
    expect(await screen.findByText(/não foi possível copiar/i)).toBeInTheDocument()
    expect(screen.getByLabelText('Markdown do card')).toHaveValue('# PRD-1')
  })
  it('histórico mostra quem e quando; texto do produto não vira HTML', async () => {
    const c = card({ title: field('<img src=x onerror=alert(1)>') })
    mockFetch(base({
      'GET /api/cards/PRD-1': detail(c, [], [{ id: 1, card_id: 1, member_id: 2, field: 'goal', old: 'a', new: 'b', origin: 'web', at: '2026-11-18T12:00:00Z' }]),
    }))
    const { container } = wrap(ui, '/card/PRD-1')
    const hist = await screen.findByRole('region', { name: 'Histórico' })
    expect(hist).toHaveTextContent('Beto')
    expect(hist).toHaveTextContent('Objetivo')
    expect(container.querySelector('img')).toBeNull()
  })
})
