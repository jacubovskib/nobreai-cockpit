import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { NewCard } from './NewCard'
import { ASSISTANT_PROMPT } from '../assistantPrompt'
import { ana, beto, card, mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const ui = <Routes><Route path="/novo" element={<NewCard />} /><Route path="/card/:key" element={<p>página do card</p>} /></Routes>
const projs = [{ id: 1, name: 'api', repo_url: 'h/o/api', created_at: '' }, { id: 2, name: 'web', repo_url: 'h/o/web', created_at: '' }]
const bodies = (f: ReturnType<typeof mockFetch>, method: string) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === method).map((c) => JSON.parse((c[1] as RequestInit).body as string))

const padrao = { type: 'tarefa', priority: 'media', points: null, labels: [] }

describe('NewCard', () => {
  it('sem projeto o botão Criar fica desabilitado', async () => {
    mockFetch({ 'GET /api/projects': [] })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Título'), 'x')
    expect(screen.getByRole('button', { name: 'Criar' })).toBeDisabled()
    expect(await screen.findByText(/Nenhum projeto cadastrado/)).toBeInTheDocument()
  })
  it('colar markdown preenche os campos', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'POST /api/markdown/parse': { title: 'T', goal: 'G', done_when: 'P' },
    })
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('button', { name: 'Colar markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# T')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('T'))
    expect(screen.getByLabelText('Objetivo')).toHaveValue('G')
    expect(screen.getByLabelText('Pronto quando')).toHaveValue('P')
    expect(bodies(f, 'POST')).toEqual([{ text: '# T' }])
  })
  it('colar markdown parcial preenche só as seções que vieram', async () => {
    // O servidor devolve "" para a seção que falta no markdown colado.
    const respostas = [{ title: 'Só título', goal: '', done_when: '' }, { title: '', goal: '', done_when: 'Testes passam' }]
    let n = 0
    mockFetch({ 'GET /api/projects': projs, 'POST /api/markdown/parse': () => ({ body: respostas[n++] }) })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Objetivo'), 'objetivo digitado')
    await userEvent.click(screen.getByRole('button', { name: 'Colar markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# Só título')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('Só título'))
    expect(screen.getByLabelText('Objetivo')).toHaveValue('objetivo digitado')
    expect(screen.getByLabelText('Pronto quando')).toHaveValue('')
    // Segunda colagem só com "Pronto quando": o título e o objetivo ficam.
    await userEvent.click(screen.getByRole('button', { name: 'Colar markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '## Pronto quando')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Pronto quando')).toHaveValue('Testes passam'))
    expect(screen.getByLabelText('Título')).toHaveValue('Só título')
    expect(screen.getByLabelText('Objetivo')).toHaveValue('objetivo digitado')
  })
  it('mostra o prompt e copia', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    const write = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    await userEvent.click(await screen.findByRole('button', { name: 'Como pedir ao seu assistente' }))
    expect(screen.getByText(/Escreva o pedido para o time/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Copiar prompt' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(ASSISTANT_PROMPT))
    expect(await screen.findByText('Copiado')).toBeInTheDocument()
  })
  it('sem clipboard avisa', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn().mockRejectedValue(new Error('x')) }, configurable: true })
    await userEvent.click(await screen.findByRole('button', { name: 'Como pedir ao seu assistente' }))
    await userEvent.click(screen.getByRole('button', { name: 'Copiar prompt' }))
    expect(await screen.findByText(/Não foi possível copiar/)).toBeInTheDocument()
  })
  it('criar navega para o card', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-9' }) }),
    })
    wrap(ui, '/novo')
    await screen.findByRole('option', { name: 'web' })
    await userEvent.selectOptions(screen.getByLabelText('Projeto'), '2')
    await userEvent.type(screen.getByLabelText('Título'), 'Meu card')
    await userEvent.type(screen.getByLabelText('Objetivo'), 'obj')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    expect(await screen.findByText('página do card')).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent('/card/PRD-9')
    expect(bodies(f, 'POST')).toEqual([{ project_id: 2, title: 'Meu card', goal: 'obj', done_when: '', ...padrao }])
  })
  it('responsável opcional vai no corpo quando escolhido', async () => {
    const f = mockFetch({
      'GET /api/projects': [projs[0]],
      'GET /api/members': [ana, beto],
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-3' }) }),
    })
    wrap(ui, '/novo')
    const sel = await screen.findByLabelText('Responsável (opcional)')
    await screen.findByRole('option', { name: 'Beto' })
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['sem responsável', 'Ana', 'Beto'])
    await userEvent.selectOptions(sel, '2')
    await userEvent.type(screen.getByLabelText('Título'), 'Com dono')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    expect(await screen.findByText('página do card')).toBeInTheDocument()
    expect(bodies(f, 'POST')).toEqual([{ project_id: 1, title: 'Com dono', goal: '', done_when: '', ...padrao, assignee_id: 2 }])
  })
  it('mostra o erro do servidor', async () => {
    mockFetch({ 'GET /api/projects': [projs[0]], 'POST /api/cards': () => ({ status: 400, body: { error: 'o título deve ter no máximo 200 caracteres' } }) })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Título'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('200 caracteres')
  })
  it('novo card manda tipo, prioridade, pontos e labels', async () => {
    const f = mockFetch({ 'GET /api/projects': projs.slice(0, 1), 'GET /api/cards': [], 'POST /api/cards': { body: card() } })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Título'), 'x')
    await waitFor(() => expect(screen.getByLabelText('Projeto')).toHaveValue('1'))
    await userEvent.selectOptions(screen.getByLabelText('Tipo'), 'bug')
    await userEvent.selectOptions(screen.getByLabelText('Prioridade'), 'alta')
    await userEvent.type(screen.getByLabelText('Pontos'), '2')
    await userEvent.type(screen.getByLabelText(/^Labels/), 'a b')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    await waitFor(() => expect(bodies(f, 'POST')).toHaveLength(1))
    expect(bodies(f, 'POST')[0]).toMatchObject({ type: 'bug', priority: 'alta', points: 2, labels: ['a', 'b'] })
  })
})
