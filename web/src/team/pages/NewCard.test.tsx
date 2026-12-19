import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { NewCard } from './NewCard'
import { ASSISTANT_PROMPT } from '../assistantPrompt'
import { CAN_MEMBRO, ana, beto, card, field, gate, mockFetch as mockRotas, wrap } from '../testutil'
import type { Action } from '../types'

afterEach(() => vi.unstubAllGlobals())

// Toda rota da página precisa do /api/me: Criar e o tipo seguem o me.can.
const mockFetch = (r: Record<string, unknown>) => mockRotas({ 'GET /api/me': beto, ...r })
const sem = (...a: Action[]) => ({ ...beto, can: CAN_MEMBRO.filter((x) => !a.includes(x)) })

const ui = <Routes><Route path="/novo" element={<NewCard />} /><Route path="/card/:key" element={<p>página do card</p>} /></Routes>
const projs = [{ id: 1, name: 'api', repo_url: 'h/o/api', created_at: '' }, { id: 2, name: 'web', repo_url: 'h/o/web', created_at: '' }]
const bodies = (f: ReturnType<typeof mockRotas>, method: string) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === method).map((c) => JSON.parse((c[1] as RequestInit).body as string))

const base = { type: 'historia', priority: 'media', points: null, labels: [], criteria: [], origin: 'web' }
const sprints = [
  { id: 3, number: 3, name: 'Sprint 3', state: 'encerrado' },
  { id: 4, number: 4, name: 'Sprint 4', state: 'planejado' },
]

describe('NewCard', () => {
  beforeEach(() => localStorage.clear())
  it('epico sem projeto deixa Criar desabilitado', async () => {
    mockFetch({ 'GET /api/projects': [] })
    wrap(ui, '/novo?tipo=epico')
    await userEvent.type(await screen.findByLabelText('Nome'), 'x')
    expect(screen.getByRole('button', { name: 'Criar' })).toBeDisabled()
    expect(await screen.findByText(/Nenhum projeto cadastrado/)).toBeInTheDocument()
  })
  it('a página se chama Nova história e o item nasce sem pedir Pronto quando', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    expect(await screen.findByRole('heading', { name: 'Nova história' })).toBeInTheDocument()
    expect(screen.getByLabelText('Tipo')).toHaveValue('historia')
    expect(within(screen.getByLabelText('Tipo')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Épico', 'História', 'Tarefa', 'Bug'])
    expect(screen.queryByLabelText('Pronto quando')).toBeNull()
    expect(screen.getByLabelText('Pontos')).toHaveAttribute('step', '0.5')
    expect(screen.getByLabelText('Pontos')).toHaveAttribute('min', '0')
    expect(document.querySelectorAll('#c-pontos-sugestoes option')).toHaveLength(6)
  })
  it('cria item com critérios, pontos, épico e sprint', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'GET /api/cards': [card({ id: 7, key: 'PRD-7', type: 'epico', title: field('Pagamentos') })],
      'GET /api/sprints': sprints,
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-9' }) }),
    })
    wrap(ui, '/novo')
    await screen.findByRole('option', { name: 'Sprint 4 (planejado)' })
    await screen.findByRole('option', { name: /PRD-7/ })
    expect(screen.queryByRole('option', { name: /Sprint 3/ })).toBeNull()
    expect(within(screen.getByLabelText('Sprint')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Backlog', 'Sprint 4 (planejado)'])
    await userEvent.type(screen.getByLabelText('Título'), 'Pagar com cartão')
    await userEvent.type(screen.getByLabelText('Objetivo'), 'obj')
    await userEvent.type(screen.getByLabelText(/^Critérios de aceite/), 'a{enter}b')
    await userEvent.type(screen.getByLabelText('Pontos'), '3')
    await userEvent.selectOptions(screen.getByLabelText('Épico'), '7')
    await userEvent.selectOptions(screen.getByLabelText('Sprint'), '4')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    expect(await screen.findByText('página do card')).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent('/card/PRD-9')
    const [b] = bodies(f, 'POST')
    expect(b).toMatchObject({ type: 'historia', title: 'Pagar com cartão', goal: 'obj', criteria: ['a', 'b'], points: 3, parent_id: 7, sprint_id: 4, origin: 'web' })
    expect(b).not.toHaveProperty('project_id')
    expect(b).not.toHaveProperty('done_when')
  })
  it('sem a rota de sprints o seletor fica só com Backlog', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    await screen.findByRole('option', { name: 'api' })
    expect(within(screen.getByLabelText('Sprint')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Backlog'])
  })
  it('projeto e responsável opcionais vão no corpo quando escolhidos', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'GET /api/members': [ana, beto],
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-3' }) }),
    })
    wrap(ui, '/novo')
    const sel = await screen.findByLabelText('Responsável (opcional)')
    await screen.findByRole('option', { name: 'Beto' })
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['sem responsável', 'Ana', 'Beto'])
    expect(within(screen.getByLabelText('Projeto (opcional)')).getAllByRole('option').map((o) => o.textContent)).toEqual(['sem projeto ainda', 'api', 'web'])
    await userEvent.selectOptions(sel, '2')
    await userEvent.selectOptions(screen.getByLabelText('Projeto (opcional)'), '2')
    await userEvent.type(screen.getByLabelText('Título'), 'Com dono')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    expect(await screen.findByText('página do card')).toBeInTheDocument()
    expect(bodies(f, 'POST')[0]).toMatchObject({ ...base, project_id: 2, title: 'Com dono', assignee_id: 2 })
  })
  it('?tipo=epico mostra cor e meta e cria épico', async () => {
    const f = mockFetch({
      'GET /api/projects': [projs[0]],
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-5', type: 'epico' }) }),
    })
    wrap(ui, '/novo?tipo=epico')
    expect(await screen.findByRole('heading', { name: 'Novo épico' })).toBeInTheDocument()
    expect(screen.getByLabelText('Tipo')).toHaveValue('epico')
    expect(screen.getAllByRole('radio')).toHaveLength(8)
    expect(screen.queryByLabelText('Critérios de aceite (um por linha)')).toBeNull()
    await userEvent.type(screen.getByLabelText('Nome'), 'Pagamentos')
    await userEvent.type(screen.getByLabelText('Descrição'), 'Tudo de cobrança')
    await userEvent.click(screen.getByRole('radio', { name: 'roxo' }))
    await userEvent.type(screen.getByLabelText('Meta em sprint (opcional)'), '16')
    await waitFor(() => expect(screen.getByLabelText('Projeto')).toHaveValue('1'))
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    expect(await screen.findByText('página do card')).toBeInTheDocument()
    expect(bodies(f, 'POST')[0]).toMatchObject({ type: 'epico', title: 'Pagamentos', goal: 'Tudo de cobrança', epic_color: 'roxo', target_sprint: 16, project_id: 1, origin: 'web' })
  })
  it('colar markdown preenche os campos', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'POST /api/markdown/parse': { title: 'T', goal: 'G', done_when: '', criteria: [], points: null, type: '', epic: '' },
    })
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# T')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('T'))
    expect(screen.getByLabelText('Objetivo')).toHaveValue('G')
    expect(bodies(f, 'POST')).toEqual([{ text: '# T' }])
  })
  it('colar markdown parcial preenche só as seções que vieram', async () => {
    // O servidor devolve "" para a seção que falta no markdown colado.
    const respostas = [{ title: 'Só título', goal: '', done_when: '' }, { title: '', goal: '', done_when: '', criteria: ['Testes passam'] }]
    let n = 0
    mockFetch({ 'GET /api/projects': projs, 'POST /api/markdown/parse': () => ({ body: respostas[n++] }) })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Objetivo'), 'objetivo digitado')
    await userEvent.click(screen.getByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# Só título')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('Só título'))
    expect(screen.getByLabelText('Objetivo')).toHaveValue('objetivo digitado')
    expect(screen.getByLabelText(/^Critérios de aceite/)).toHaveValue('')
    // Segunda colagem só com critérios: o título e o objetivo ficam.
    await userEvent.click(screen.getByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '## Critérios')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText(/^Critérios de aceite/)).toHaveValue('Testes passam'))
    expect(screen.getByLabelText('Título')).toHaveValue('Só título')
    expect(screen.getByLabelText('Objetivo')).toHaveValue('objetivo digitado')
  })
  it('colar preenche critérios e manda origem markdown com o assistente', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'GET /api/cards': [card({ id: 7, key: 'PRD-7', type: 'epico', title: field('Pagamentos') })],
      'POST /api/markdown/parse': { title: 'T', goal: 'G', done_when: '', criteria: ['a', 'b'], points: 5, type: 'bug', epic: 'pagamentos' },
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-9' }) }),
    })
    wrap(ui, '/novo')
    await screen.findByRole('option', { name: /PRD-7/ })
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.selectOptions(screen.getByLabelText('De qual assistente?'), 'Gemini')
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# T')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('T'))
    expect(screen.getByLabelText(/^Critérios de aceite/)).toHaveValue('a\nb')
    expect(screen.getByLabelText('Pontos')).toHaveValue(5)
    expect(screen.getByLabelText('Tipo')).toHaveValue('bug')
    expect(screen.getByLabelText('Épico')).toHaveValue('7')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    await screen.findByText('página do card')
    expect(bodies(f, 'POST').at(-1)).toMatchObject({ type: 'bug', criteria: ['a', 'b'], points: 5, parent_id: 7, origin: 'markdown', created_via: 'Gemini' })
  })
  it('épico colado sem correspondência fica sem épico; não dizer manda created_via vazio', async () => {
    const f = mockFetch({
      'GET /api/projects': projs,
      'GET /api/cards': [],
      'POST /api/markdown/parse': { title: 'T', goal: '', done_when: '', criteria: [], points: null, type: 'historia', epic: 'Inexistente' },
      'POST /api/cards': () => ({ status: 201, body: card({ key: 'PRD-9' }) }),
    })
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.selectOptions(screen.getByLabelText('De qual assistente?'), 'não dizer')
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# T')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('T'))
    expect(screen.getByLabelText('Épico')).toHaveValue('')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    await screen.findByText('página do card')
    const [b] = bodies(f, 'POST').slice(-1)
    expect(b).toMatchObject({ origin: 'markdown', created_via: '' })
    expect(b).not.toHaveProperty('parent_id')
  })
  it('lembra o assistente escolhido', async () => {
    mockFetch({ 'GET /api/projects': projs })
    const a = wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    expect(screen.getByLabelText('De qual assistente?')).toHaveValue('')
    await userEvent.selectOptions(screen.getByLabelText('De qual assistente?'), 'Copilot')
    expect(localStorage.getItem('nobre-team:assistente')).toBe('Copilot')
    a.unmount()
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    expect(screen.getByLabelText('De qual assistente?')).toHaveValue('Copilot')
  })
  it('sem armazenamento o assistente não quebra', async () => {
    mockFetch({ 'GET /api/projects': projs })
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('bloqueado') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('bloqueado') })
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.selectOptions(screen.getByLabelText('De qual assistente?'), 'Claude')
    expect(screen.getByLabelText('De qual assistente?')).toHaveValue('Claude')
    vi.restoreAllMocks()
  })
  it('Criar fica desabilitado com envio pendente', async () => {
    const g = gate()
    const f = mockFetch({
      'GET /api/projects': projs,
      'POST /api/cards': async () => { await g.wait; return { status: 201, body: card({ key: 'PRD-9' }) } },
    })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Título'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Criar' })).toBeDisabled())
    expect(screen.queryByText('página do card')).toBeNull()
    expect(bodies(f, 'POST')).toHaveLength(1)
    g.release()
    expect(await screen.findByText('página do card')).toBeInTheDocument()
  })
  it('mostra o prompt e copia', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    const write = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.click(screen.getByRole('button', { name: 'Como pedir ao seu assistente' }))
    expect(screen.getByText(/Escreva o pedido para o time/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Copiar prompt' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(ASSISTANT_PROMPT))
    expect(await screen.findByText('Copiado')).toBeInTheDocument()
  })
  it('sem clipboard avisa', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn().mockRejectedValue(new Error('x')) }, configurable: true })
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.click(screen.getByRole('button', { name: 'Como pedir ao seu assistente' }))
    await userEvent.click(screen.getByRole('button', { name: 'Copiar prompt' }))
    expect(await screen.findByText(/Não foi possível copiar/)).toBeInTheDocument()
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
    await userEvent.selectOptions(screen.getByLabelText('Tipo'), 'bug')
    await userEvent.selectOptions(screen.getByLabelText('Prioridade'), 'alta')
    await userEvent.type(screen.getByLabelText('Pontos'), '2')
    await userEvent.type(screen.getByLabelText(/^Labels/), 'a b')
    await userEvent.click(screen.getByRole('button', { name: 'Criar' }))
    await waitFor(() => expect(bodies(f, 'POST')).toHaveLength(1))
    expect(bodies(f, 'POST')[0]).toMatchObject({ type: 'bug', priority: 'alta', points: 2, labels: ['a', 'b'] })
  })
  it('sem editar_backlog Criar fica desabilitado para história', async () => {
    mockFetch({ 'GET /api/me': sem('editar_backlog'), 'GET /api/projects': projs })
    wrap(ui, '/novo')
    await userEvent.type(await screen.findByLabelText('Título'), 'x')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Criar' })).toBeDisabled())
  })
  it('sem editar_epico o tipo Épico fica desabilitado e ?tipo=epico não cria', async () => {
    mockFetch({ 'GET /api/me': sem('editar_epico'), 'GET /api/projects': projs.slice(0, 1) })
    const a = wrap(ui, '/novo')
    const tipo = await screen.findByLabelText('Tipo')
    await waitFor(() => expect(within(tipo).getByRole('option', { name: 'Épico' })).toBeDisabled())
    expect(within(tipo).getByRole('option', { name: 'História' })).not.toBeDisabled()
    a.unmount()
    wrap(ui, '/novo?tipo=epico')
    await userEvent.type(await screen.findByLabelText('Nome'), 'x')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Criar' })).toBeDisabled())
  })
  it('abre no Formulário; a aba Colar Markdown troca o conteúdo e guarda o que foi digitado', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    expect(await screen.findByRole('tab', { name: 'Formulário' })).toHaveAttribute('aria-selected', 'true')
    await userEvent.type(screen.getByLabelText('Título'), 'rascunho')
    // As duas abas ficam montadas (keepMounted): a inativa está escondida, não ausente.
    expect(screen.getByLabelText('Markdown colado')).not.toBeVisible()
    await userEvent.click(screen.getByRole('tab', { name: 'Colar Markdown' }))
    expect(screen.getByRole('tab', { name: 'Colar Markdown' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByLabelText('Markdown colado')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Preencher' })).toBeDisabled()
    // Na aba a colagem já vem aberta: não há Fechar, nem os campos do formulário, nem Criar.
    expect(screen.queryByRole('button', { name: 'Fechar' })).toBeNull()
    expect(screen.getByLabelText('Título')).not.toBeVisible()
    expect(screen.queryByRole('button', { name: 'Criar' })).toBeNull()
    await userEvent.click(screen.getByRole('tab', { name: 'Formulário' }))
    expect(screen.getByLabelText('Título')).toHaveValue('rascunho')
  })
  it('Preencher volta ao Formulário; erro da leitura fica na aba de colagem', async () => {
    let falha = true
    mockFetch({
      'GET /api/projects': projs,
      'POST /api/markdown/parse': () => (falha ? { status: 400, body: { error: 'markdown sem título' } } : { body: { title: 'T', goal: '', done_when: '' } }),
    })
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('markdown sem título')
    expect(screen.getByRole('tab', { name: 'Colar Markdown' })).toHaveAttribute('aria-selected', 'true')
    falha = false
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await waitFor(() => expect(screen.getByRole('tab', { name: 'Formulário' })).toHaveAttribute('aria-selected', 'true'))
    expect(screen.getByLabelText('Título')).toHaveValue('T')
  })
  it('o markdown colado continua lá depois de ir ao formulário e voltar', async () => {
    mockFetch({ 'GET /api/projects': projs })
    wrap(ui, '/novo')
    await userEvent.click(await screen.findByRole('tab', { name: 'Colar Markdown' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Markdown colado' }), '# Rascunho')
    await userEvent.click(screen.getByRole('tab', { name: 'Formulário' }))
    expect(screen.queryByRole('textbox', { name: 'Markdown colado' })).toBeNull()
    await userEvent.click(screen.getByRole('tab', { name: 'Colar Markdown' }))
    expect(screen.getByRole('textbox', { name: 'Markdown colado' })).toHaveValue('# Rascunho')
  })
})
