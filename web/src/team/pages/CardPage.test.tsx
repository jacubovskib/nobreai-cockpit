import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { CardPage } from './CardPage'
import { ana, beto, card, field, gate, mockFetch, wrap } from '../testutil'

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
  'GET /api/me': beto,
  'GET /api/members': [ana, beto],
  'GET /api/projects': [{ id: 1, name: 'api', repo_url: '', created_at: '' }],
  'GET /api/cards/PRD-1': detail(),
  ...extra,
})
const bodies = (f: ReturnType<typeof mockFetch>, method: string) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === method)
    .map((c) => JSON.parse((c[1] as RequestInit).body as string))

describe('CardPage', () => {
  it('custo restrito no bloco Do dev e sessão sem tokens', async () => {
    const sessao = {
      agent: 'claude', model: 'opus', started_at: '2026-11-18T09:00:00Z', ended_at: '2026-11-18T10:00:00Z', duration_s: 3600,
      input: null, output: null, cache_read: null, cache_write: null, cost_usd: null, cost_restricted: true,
    }
    const c = card({ dev: { ...card().dev, cost_restricted: true, sessions: [sessao] } })
    mockFetch(base({ 'GET /api/cards/PRD-1': detail(c) }))
    wrap(ui, '/card/PRD-1')
    expect(await screen.findByText('Custo: custo visível só ao dono e ao admin')).toBeInTheDocument()
    expect(screen.queryByText(/tokens/)).toBeNull()
    expect(screen.queryByText(/US\$/)).toBeNull()
  })
  it('usa a moldura da história: título, faixa de metadados, coluna principal e lateral', async () => {
  mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ priority: 'alta', points: 3 })) }))
  wrap(ui, '/card/PRD-1')
  expect(await screen.findByRole('heading', { level: 1, name: 'Login social' })).toBeInTheDocument()
  const meta = screen.getByRole('group', { name: 'Metadados' })
  expect(meta).toHaveTextContent('Tarefa')
  expect(meta).toHaveTextContent('Prioridade alta')
  expect(meta).toHaveTextContent('Pontos 3')
  const lateral = screen.getByRole('complementary', { name: 'Lateral do card' })
  expect(within(lateral).getByRole('region', { name: 'Classificação' })).toBeInTheDocument()
  expect(within(lateral).getByRole('region', { name: 'Do dev' })).toBeInTheDocument()
  expect(within(lateral).queryByRole('region', { name: 'Do produto' })).toBeNull()
  expect(screen.getByRole('region', { name: 'Do produto' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '← Board' })).toHaveAttribute('href', '/agentes')
})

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
  it('colar markdown mostra a prévia e só salva ao confirmar, com os campos alterados', async () => {
    const f = mockFetch(base({
      'POST /api/markdown/parse': { title: 'Login social', goal: 'Novo objetivo', done_when: '' },
      'PATCH /api/cards/PRD-1': { card: card(), changes: [] },
    }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Colar markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# x')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    expect(await screen.findByText('Novo objetivo')).toBeInTheDocument()
    expect(bodies(f, 'PATCH')).toEqual([])
    await userEvent.click(screen.getByRole('button', { name: 'Salvar campos colados' }))
    await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ goal: 'Novo objetivo' }]))
  })
  it('com os campos colados salvando, Descartar e Colar markdown ficam desabilitados; o erro some ao descartar', async () => {
    const g = gate()
    mockFetch(base({
      'POST /api/markdown/parse': { title: 'Login social', goal: 'Novo objetivo', done_when: '' },
      'PATCH /api/cards/PRD-1': async () => { await g.wait; return { status: 400, body: { error: 'objetivo recusado' } } },
    }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Colar markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# x')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Salvar campos colados' }))
    expect(screen.getByRole('button', { name: 'Descartar' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Colar markdown' })).toBeDisabled()
    g.release()
    expect(await screen.findByRole('alert')).toHaveTextContent('objetivo recusado')
    await userEvent.click(screen.getByRole('button', { name: 'Descartar' }))
    expect(screen.queryByRole('alert')).toBeNull()
    // Nova colagem: a prévia volta sem o erro antigo.
    await userEvent.click(screen.getByRole('button', { name: 'Colar markdown' }))
    await userEvent.type(screen.getByLabelText('Markdown colado'), '# x')
    await userEvent.click(screen.getByRole('button', { name: 'Preencher' }))
    expect(await screen.findByRole('button', { name: 'Salvar campos colados' })).toBeEnabled()
    expect(screen.queryByRole('alert')).toBeNull()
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
  it('cancelar a resposta e reabrir não mostra o erro antigo', async () => {
    mockFetch(base({
      'GET /api/cards/PRD-1': detail(card(), [q({})]),
      'POST /api/questions/7/answer': () => ({ status: 400, body: { error: 'resposta recusada' } }),
    }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Responder' }))
    await userEvent.type(screen.getByLabelText('Resposta'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar resposta' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('resposta recusada')
    await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    await userEvent.click(screen.getByRole('button', { name: 'Responder' }))
    expect(screen.getByLabelText('Resposta')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
  })
  it('com a resposta pendente, Enviar e Cancelar ficam desabilitados', async () => {
    const g = gate()
    const f = mockFetch(base({
      'GET /api/cards/PRD-1': detail(card(), [q({})]),
      'POST /api/questions/7/answer': async () => { await g.wait; return { body: { id: 7 } } },
    }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Responder' }))
    await userEvent.type(screen.getByLabelText('Resposta'), 'primeira')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar resposta' }))
    expect(screen.getByRole('button', { name: 'Cancelar' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Enviar resposta' })).toBeDisabled()
    g.release()
    await waitFor(() => expect(screen.queryByLabelText('Resposta')).toBeNull())
    expect(bodies(f, 'POST')).toEqual([{ answer: 'primeira' }])
  })
  it('cancelar o card com sucesso fecha a confirmação', async () => {
    // O GET segue devolvendo o card ativo: quem fecha a confirmação é o sucesso do POST.
    const f = mockFetch(base({ 'POST /api/cards/PRD-1/cancel': () => ({ status: 204 }) }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Cancelar card' }))
    await userEvent.click(screen.getByRole('button', { name: 'Confirmar cancelamento' }))
    await waitFor(() => expect(screen.queryByText('Cancelar este card?')).toBeNull())
    expect(screen.getByRole('button', { name: 'Cancelar card' })).toBeInTheDocument()
    expect(f.mock.calls.some((c) => c[0] === '/api/cards/PRD-1/cancel')).toBe(true)
  })
  it('voltar do cancelamento do card limpa o erro', async () => {
    mockFetch(base({ 'POST /api/cards/PRD-1/cancel': () => ({ status: 409, body: { error: 'não deu para cancelar' } }) }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Cancelar card' }))
    await userEvent.click(screen.getByRole('button', { name: 'Confirmar cancelamento' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('não deu para cancelar')
    await userEvent.click(screen.getByRole('button', { name: 'Voltar' }))
    expect(screen.queryByRole('alert')).toBeNull()
  })
  it('em Revisão: aprovar, e devolver exige o motivo', async () => {
    const rev = card({ column: 'revisao' })
    const f = mockFetch(base({
      'GET /api/cards/PRD-1': detail(rev),
      'POST /api/cards/PRD-1/return': { card: rev, question: {} },
      'POST /api/cards/PRD-1/approve': rev,
    }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Aprovar' }))
    expect(screen.getByText('Aprovar e mover para Concluído?')).toBeInTheDocument()
    expect(bodies(f, 'POST')).toEqual([])
    await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    await userEvent.click(screen.getByRole('button', { name: 'Devolver' }))
    await userEvent.click(screen.getByRole('button', { name: 'Enviar devolução' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('explique por que está devolvendo')
    expect(bodies(f, 'POST')).toEqual([])
    await userEvent.type(screen.getByLabelText('Motivo'), 'falta teste')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar devolução' }))
    await waitFor(() => expect(bodies(f, 'POST')).toEqual([{ question: 'falta teste' }]))
  })
  it('com a devolução pendente, Cancelar e Aprovar ficam desabilitados; o erro some ao cancelar', async () => {
    const rev = card({ column: 'revisao' })
    const g = gate()
    mockFetch(base({
      'GET /api/cards/PRD-1': detail(rev),
      'POST /api/cards/PRD-1/return': async () => { await g.wait; return { status: 409, body: { error: 'devolução recusada' } } },
    }))
    wrap(ui, '/card/PRD-1')
    const sec = await screen.findByRole('region', { name: 'Revisão' })
    await userEvent.click(within(sec).getByRole('button', { name: 'Devolver' }))
    await userEvent.type(within(sec).getByLabelText('Motivo'), 'falta teste')
    await userEvent.click(within(sec).getByRole('button', { name: 'Enviar devolução' }))
    expect(within(sec).getByRole('button', { name: 'Cancelar' })).toBeDisabled()
    expect(within(sec).getByRole('button', { name: 'Aprovar' })).toBeDisabled()
    g.release()
    expect(await within(sec).findByRole('alert')).toHaveTextContent('devolução recusada')
    await userEvent.click(within(sec).getByRole('button', { name: 'Cancelar' }))
    expect(within(sec).queryByRole('alert')).toBeNull()
    await userEvent.click(within(sec).getByRole('button', { name: 'Aprovar' }))
    expect(within(sec).queryByRole('alert')).toBeNull()
  })
  it('aprovar só envia depois de Confirmar', async () => {
    const rev = card({ column: 'revisao' })
    const f = mockFetch(base({ 'GET /api/cards/PRD-1': detail(rev), 'POST /api/cards/PRD-1/approve': rev }))
    wrap(ui, '/card/PRD-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Aprovar' }))
    expect(f.mock.calls.some((c) => (c[1] as RequestInit | undefined)?.method === 'POST')).toBe(false)
    await userEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    await waitFor(() => expect(f.mock.calls.some((c) => c[0] === '/api/cards/PRD-1/approve')).toBe(true))
  })
  it('limpar o responsável envia assignee_id null', async () => {
    const f = mockFetch(base({
      'GET /api/cards/PRD-1': detail(card({ assignee_id: 2 })),
      'PATCH /api/cards/PRD-1': { card: card(), changes: [] },
    }))
    wrap(ui, '/card/PRD-1')
    const sel = await screen.findByLabelText('Responsável')
    await waitFor(() => expect(sel).toHaveValue('2'))
    await userEvent.selectOptions(sel, '')
    await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ assignee_id: null }]))
  })
  it('mostra decisões, arquivos, pendências e sessões tipados, sem JSON cru', async () => {
    const d = {
      ...card().dev,
      last_seen: '2026-11-18T09:00:00Z',
      decisions: [{ what: 'Usar OAuth', why: 'já temos o provedor', at: '2026-11-18T08:00:00Z' }],
      files: [{ path: 'internal/auth/login.go', lines: '10-40', why: 'ponto de entrada' }, { path: '<b>a.go</b>', lines: '', why: 'x' }],
      todos: [{ text: 'Testar', done: false }, { text: 'Escrever', done: true }],
      sessions: [{ agent: 'claude', model: 'opus', started_at: '2026-11-18T08:00:00Z', ended_at: null, duration_s: 3720, input: 1000, output: 500, cache_read: 0, cache_write: 0, cost_usd: 1.5 }],
      pause_reason: 'esperando revisão', handoff_incomplete: true, blocked_by: 'PRD-9',
    }
    mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ dev: d, synced: true })) }))
    const { container } = wrap(ui, '/card/PRD-1')
    const sec = await screen.findByRole('region', { name: 'Do dev' })
    expect(within(sec).getByText('Usar OAuth — já temos o provedor')).toBeInTheDocument()
    expect(within(sec).getByText('internal/auth/login.go')).toBeInTheDocument()
    expect(sec).toHaveTextContent('(10-40) — ponto de entrada')
    expect(within(sec).getByText('<b>a.go</b>')).toBeInTheDocument()
    expect(within(sec).getByText('☐ Testar')).toBeInTheDocument()
    expect(within(sec).getByText('☑ Escrever')).toBeInTheDocument()
    expect(sec).toHaveTextContent('claude · opus')
    expect(sec).toHaveTextContent('1h02min')
    expect(sec).toHaveTextContent('1500 tokens')
    expect(sec).toHaveTextContent('US$ 1,50')
    expect(sec).toHaveTextContent('Pausa: esperando revisão')
    expect(sec).toHaveTextContent('Handoff incompleto')
    expect(sec).toHaveTextContent('Bloqueado por: PRD-9')
    expect(sec.textContent).not.toMatch(/[{}]|"/)
    expect(screen.queryByText('ainda sem notícia do Cockpit do dev')).toBeNull()
    expect(container.querySelector('b')).toBeNull()
  })
  it('sem custo mostra só a duração', async () => {
    const d = { ...card().dev, sessions: [{ agent: 'claude', model: 'opus', started_at: '2026-11-18T08:00:00Z', ended_at: null, duration_s: 600, input: null, output: null, cache_read: null, cache_write: null, cost_usd: null }] }
    mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ dev: d })) }))
    wrap(ui, '/card/PRD-1')
    const sec = await screen.findByRole('region', { name: 'Do dev' })
    expect(sec).toHaveTextContent('10min')
    expect(sec).not.toHaveTextContent('tokens')
    expect(sec).not.toHaveTextContent('US$')
  })
  it('card com sync parada mostra desde quando', async () => {
    mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ synced: true, sync_stopped_at: '2026-11-20T12:00:00Z' })) }))
    wrap(ui, '/card/PRD-1')
    expect(await screen.findByText(/sem sincronização desde/)).toBeInTheDocument()
  })
  it('card sincronizado desabilita cancelar e responsável', async () => {
    mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ synced: true })) }))
    wrap(ui, '/card/PRD-1')
    const sel = await screen.findByLabelText('Responsável')
    expect(sel).toBeDisabled()
    const cancel = screen.getByRole('button', { name: 'Cancelar card' })
    expect(cancel).toBeDisabled()
    expect(cancel).toHaveAccessibleDescription('disponível quando a descida chegar (plano 2b)')
    expect(sel).toHaveAccessibleDescription('disponível quando a descida chegar (plano 2b)')
  })
  it('pergunta do dispositivo sem resposta pela web', async () => {
    mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ synced: true }), [q({ from_device: true })]) }))
    wrap(ui, '/card/PRD-1')
    const sec = await screen.findByRole('region', { name: 'Perguntas' })
    expect(await within(sec).findByText('Qual provedor?')).toBeInTheDocument()
    expect(within(sec).queryByRole('button', { name: 'Responder' })).toBeNull()
    expect(within(sec).getByText('disponível quando a descida chegar (plano 2b)')).toBeInTheDocument()
  })
  it('mantém o rascunho quando o servidor muda e avisa', async () => {
    let n = 0
    mockFetch(base({
      'GET /api/cards/PRD-1': () => ({ body: detail(card({ goal: field(n++ === 0 ? 'Entrar com Google' : 'Mudou por outro') })) }),
    }))
    const { qc } = wrap(ui, '/card/PRD-1')
    const goal = await screen.findByLabelText('Objetivo')
    await userEvent.type(goal, ' mais')
    await qc.invalidateQueries({ queryKey: ['card', 'PRD-1'] })
    expect(await screen.findByText(/Este campo mudou no servidor; salve para sobrescrever ou recarregue\./)).toBeInTheDocument()
    expect(screen.getByLabelText('Objetivo')).toHaveValue('Entrar com Google mais')
  })
  it('sem edição local o campo acompanha o servidor', async () => {
    let n = 0
    mockFetch(base({
      'GET /api/cards/PRD-1': () => ({ body: detail(card({ goal: field(n++ === 0 ? 'A' : 'B') })) }),
    }))
    const { qc } = wrap(ui, '/card/PRD-1')
    await waitFor(async () => expect(await screen.findByLabelText('Objetivo')).toHaveValue('A'))
    await qc.invalidateQueries({ queryKey: ['card', 'PRD-1'] })
    await waitFor(() => expect(screen.getByLabelText('Objetivo')).toHaveValue('B'))
    expect(screen.queryByText(/mudou no servidor/)).toBeNull()
  })
  it('pergunta, resposta e nome de membro com HTML aparecem como texto', async () => {
    const evil = { ...beto, name: '<i>Beto</i>' }
    const payload = '<img src=x onerror=alert(1)>'
    mockFetch(base({
      'GET /api/cards/PRD-1': {
        card: card(), changes: [],
        questions: [q({ text: payload, answer: '<script>alert(2)</script>', answered_by: 2, answered_at: '2026-11-18T11:00:00Z' })],
        members_by_id: { '1': ana, '2': evil },
      },
    }))
    const { container } = wrap(ui, '/card/PRD-1')
    expect(await screen.findByText(payload)).toBeInTheDocument()
    expect(screen.getByText(/<script>alert\(2\)<\/script>/)).toBeInTheDocument()
    expect(container.querySelector('img, script, i')).toBeNull()
    expect(container.textContent).toContain('<i>Beto</i>')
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
  it('histórico com nomes de coluna e cancelamento legíveis', async () => {
    mockFetch(base({
      'GET /api/cards/PRD-1': detail(card(), [], [
        { id: 1, card_id: 1, member_id: 1, field: 'column', old: 'revisao', new: 'concluido', origin: 'web', at: '2026-11-18T12:00:00Z' },
        { id: 2, card_id: 1, member_id: 2, field: 'canceled', old: '', new: 'true', origin: 'web', at: '2026-11-18T13:00:00Z' },
        { id: 3, card_id: 1, member_id: 1, field: 'assignee_id', old: '2', new: '', origin: 'web', at: '2026-11-18T14:00:00Z' },
      ]),
    }))
    wrap(ui, '/card/PRD-1')
    const hist = await screen.findByRole('region', { name: 'Histórico' })
    const items = within(hist).getAllByRole('listitem').map((li) => li.textContent)
    expect(items[0]).toMatch(/^Ana mudou Responsável em .*: Beto → sem responsável$/)
    expect(items[1]).toMatch(/^Beto cancelou o card em .* \(web\)$/)
    expect(items[2]).toMatch(/^Ana mudou coluna em .*: Revisão → Concluído$/)
    expect(hist).not.toHaveTextContent('true')
  })
  it('histórico dos campos de classificação em português', async () => {
    const ch = (id: number, f: string, old: string, nw: string) => ({ id, card_id: 1, member_id: 1, field: f, old, new: nw, origin: 'web', at: '2026-11-18T12:00:00Z' })
    mockFetch(base({
      'GET /api/cards/PRD-1': detail(card(), [], [
        ch(1, 'type', 'tarefa', 'historia'), ch(2, 'priority', 'media', 'mais_alta'), ch(3, 'points', '', '0.5'),
        ch(4, 'labels', '', 'api,web'), ch(5, 'parent_id', '', 'PRD-9'),
        ch(6, 'points', '3', ''), ch(7, 'labels', 'api', ''), ch(8, 'parent_id', 'PRD-9', ''),
      ]),
    }))
    wrap(ui, '/card/PRD-1')
    const hist = await screen.findByRole('region', { name: 'Histórico' })
    const items = within(hist).getAllByRole('listitem').map((li) => li.textContent?.replace(/ em .*\(web\):/, ':'))
    expect(items).toEqual([
      'Ana mudou Épico: PRD-9 → sem épico',
      'Ana mudou Labels: api → sem labels',
      'Ana mudou Pontos: 3 → sem pontos',
      'Ana mudou Épico: sem épico → PRD-9',
      'Ana mudou Labels: sem labels → api, web',
      'Ana mudou Pontos: sem pontos → 0,5',
      'Ana mudou Prioridade: Média → Mais alta',
      'Ana mudou Tipo: Tarefa → História',
    ])
  })
  it('avisa que o Cockpit do dev ainda não recebe os cards', async () => {
    mockFetch(base())
    wrap(ui, '/card/PRD-1')
    expect(await screen.findByRole('note')).toHaveTextContent('O Cockpit do dev ainda não recebe os cards: a sincronização chega na próxima etapa.')
  })
  describe('classificação (NAC-88)', () => {
    it('card da web edita a classificação', async () => {
      const f = mockFetch(base({ 'PATCH /api/cards/PRD-1': { body: card() } }))
      wrap(ui, '/card/PRD-1')
      await userEvent.selectOptions(await screen.findByLabelText('Prioridade'), 'alta')
      await userEvent.click(screen.getByRole('button', { name: 'Salvar classificação' }))
      await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ priority: 'alta' }]))
    })
    it('card do dev mostra a classificação só leitura', async () => {
      mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ synced: true, priority: 'alta' })) }))
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByText('vem do dev; muda no Cockpit dele')).toBeInTheDocument()
      expect(screen.queryByRole('combobox', { name: 'Prioridade' })).toBeNull()
    })
    it('épico lista as filhas', async () => {
      const filha = { key: 'PRD-5', title: 'Tela de login', column: 'backlog', points: 2 }
      mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ type: 'epico', children: [filha] })) }))
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByText('PRD-5')).toBeInTheDocument()
      expect(screen.getByText(/Tela de login/)).toBeInTheDocument()
    })
    it('seletor de épico: épicos da web vivos de qualquer projeto, menos o próprio card', async () => {
      const ep = (o: object) => card({ type: 'epico', ...o })
      mockFetch(base({
        'GET /api/projects': [{ id: 1, name: 'api', repo_url: '', created_at: '' }, { id: 2, name: 'web', repo_url: '', created_at: '' }],
        'GET /api/cards': [
          ep({ id: 2, key: 'PRD-2', title: field('Mesmo projeto') }),
          ep({ id: 3, key: 'PRD-3', title: field('Outro projeto'), project_id: 2 }),
          ep({ id: 4, key: 'PRD-4', title: field('Concluído'), column: 'concluido' }),
          ep({ id: 5, key: 'PRD-5', title: field('Cancelado'), canceled_at: '2026-11-18T10:00:00Z' }),
          ep({ id: 6, key: 'PRD-6', title: field('Do dev'), synced: true }),
          ep({ id: 1, key: 'PRD-1', title: field('Login social') }),
          card({ id: 7, key: 'PRD-7', title: field('Tarefa') }),
        ],
      }))
      wrap(ui, '/card/PRD-1')
      const sel = await screen.findByLabelText('Épico')
      await waitFor(() => expect(within(sel).getAllByRole('option')).toHaveLength(3))
      await waitFor(() => expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual([
        'sem épico', 'PRD-2 · Mesmo projeto', 'PRD-3 · Outro projeto (web)',
      ]))
    })
    it('épico da web em Revisão não mostra Devolver; épico do dev mostra', async () => {
      mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ type: 'epico', column: 'revisao' })) }))
      const { unmount } = wrap(ui, '/card/PRD-1')
      expect(await screen.findByRole('button', { name: 'Aprovar' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Devolver' })).toBeNull()
      unmount()
      mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ type: 'epico', column: 'revisao', synced: true })) }))
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByRole('button', { name: 'Devolver' })).toBeInTheDocument()
    })
    it('erro 409 aparece', async () => {
      mockFetch(base({ 'PATCH /api/cards/PRD-1': () => ({ status: 409, body: { error: 'a coluna do épico segue as filhas' } }) }))
      wrap(ui, '/card/PRD-1')
      await userEvent.selectOptions(await screen.findByLabelText('Prioridade'), 'baixa')
      await userEvent.click(screen.getByRole('button', { name: 'Salvar classificação' }))
      expect(await screen.findByText('a coluna do épico segue as filhas')).toBeInTheDocument()
    })
  })
  describe('item e permissões', () => {
    const sem = (...fora: string[]) => ({ ...beto, can: beto.can.filter((a) => !fora.includes(a)) })
    it('card que não é item continua com Pronto quando e sem critérios', async () => {
      mockFetch(base())
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByLabelText('Pronto quando')).toBeInTheDocument()
      expect(screen.queryByRole('region', { name: 'Critérios de aceite' })).toBeNull()
    })
    it('sem aceitar e devolver a revisão some; cada botão segue o seu can', async () => {
      const rev = card({ column: 'revisao' })
      mockFetch(base({ 'GET /api/me': sem('aceitar'), 'GET /api/cards/PRD-1': detail(rev) }))
      const a = wrap(ui, '/card/PRD-1')
      expect(await screen.findByRole('button', { name: 'Devolver' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Aprovar' })).toBeNull()
      a.unmount()
      mockFetch(base({ 'GET /api/me': sem('devolver'), 'GET /api/cards/PRD-1': detail(rev) }))
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByRole('button', { name: 'Aprovar' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Devolver' })).toBeNull()
    })
    it('sem cancelar não há Cancelar card', async () => {
      mockFetch(base({ 'GET /api/me': sem('cancelar') }))
      wrap(ui, '/card/PRD-1')
      await screen.findByLabelText('Objetivo')
      await waitFor(() => expect(screen.queryByRole('button', { name: 'Cancelar card' })).toBeNull())
    })
    it('sem editar_backlog título e objetivo ficam só para leitura', async () => {
      mockFetch(base({ 'GET /api/me': sem('editar_backlog') }))
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByLabelText('Título')).toHaveAttribute('readonly')
      expect(screen.queryByRole('button', { name: 'Salvar título' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Salvar objetivo' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Colar markdown' })).toBeNull()
    })
    it('sem editar_backlog o Responsável fica desabilitado; épico segue o editar_epico', async () => {
      mockFetch(base({ 'GET /api/me': sem('editar_backlog') }))
      const a = wrap(ui, '/card/PRD-1')
      expect(await screen.findByLabelText('Responsável')).toBeDisabled()
      a.unmount()
      mockFetch(base({ 'GET /api/me': sem('editar_epico'), 'GET /api/cards/PRD-1': detail(card({ type: 'epico' })) }))
      const b = wrap(ui, '/card/PRD-1')
      expect(await screen.findByLabelText('Responsável')).toBeDisabled()
      b.unmount()
      mockFetch(base({ 'GET /api/me': sem('editar_backlog'), 'GET /api/cards/PRD-1': detail(card({ type: 'epico' })) }))
      wrap(ui, '/card/PRD-1')
      await screen.findByRole('button', { name: 'Salvar título' })
      expect(screen.getByLabelText('Responsável')).not.toBeDisabled()
    })
    it('épico edita pelo editar_epico, não pelo editar_backlog', async () => {
      mockFetch(base({ 'GET /api/me': sem('editar_backlog'), 'GET /api/cards/PRD-1': detail(card({ type: 'epico' })) }))
      wrap(ui, '/card/PRD-1')
      expect(await screen.findByRole('button', { name: 'Salvar título' })).toBeInTheDocument()
    })
    it('Classificação: campos por editar_backlog e pontos por estimar', async () => {
      mockFetch(base({ 'GET /api/me': sem('editar_backlog') }))
      const a = wrap(ui, '/card/PRD-1')
      await screen.findByLabelText('Pontos')
      expect(screen.queryByLabelText('Prioridade')).toBeNull()
      expect(screen.queryByLabelText(/^Labels/)).toBeNull()
      expect(screen.queryByLabelText('Épico')).toBeNull()
      a.unmount()
      mockFetch(base({ 'GET /api/me': sem('estimar') }))
      wrap(ui, '/card/PRD-1')
      await screen.findByLabelText('Prioridade')
      expect(screen.queryByLabelText('Pontos')).toBeNull()
    })
    it('sem nenhuma das duas, a Classificação não tem botão Salvar', async () => {
      mockFetch(base({ 'GET /api/me': sem('editar_backlog', 'estimar') }))
      wrap(ui, '/card/PRD-1')
      await screen.findByRole('region', { name: 'Classificação' })
      await waitFor(() => expect(screen.queryByLabelText('Prioridade')).toBeNull())
      expect(screen.queryByRole('button', { name: 'Salvar classificação' })).toBeNull()
    })
  })
  describe('ligado ao item (NAC-53)', () => {
    const avulso = () => card({ is_item: false, story_key: '', local_key: 'NAC-61', owner_member_id: 2 })
    const story = card({ id: 9, key: 'TIME-24', title: field('Recuperar senha'), is_item: true, type: 'historia' })
    const backlogView = {
      planned: null, active: { number: 1 }, summary: { count: 1, points: 0, ready: 0 }, origins: [], velocity: null,
      backlog: [{ key: 'TIME-24', title: 'Recuperar senha' }, { key: 'TIME-25', title: 'Exportar' }],
    }
    const sprint = { board: { items: [
      { key: 'TIME-25', title: 'Exportar', state: 'a_fazer' }, { key: 'TIME-30', title: 'Em revisão', state: 'revisao' }, { key: 'TIME-31', title: 'Aceita', state: 'concluido' },
    ] } }
    const avulsoRoutes = (extra: Record<string, unknown> = {}) => base({
      'GET /api/cards/PRD-1': detail(avulso()), 'GET /api/backlog': backlogView, 'GET /api/sprint': () => ({ body: sprint.board }),
      ...extra,
    })
    it('item redireciona para a história', async () => {
      mockFetch(base({ 'GET /api/cards/PRD-1': detail(card({ is_item: true })) }))
      wrap(<Routes><Route path="/card/:key" element={<CardPage />} /><Route path="/historia/:key" element={<p>história</p>} /></Routes>, '/card/PRD-1')
      expect(await screen.findByText('história')).toBeInTheDocument()
      expect(screen.getByTestId('loc')).toHaveTextContent('/historia/PRD-1')
    })
    it('implementação mostra Implementa com link', async () => {
      mockFetch(base({
        'GET /api/cards/PRD-1': detail(card({ story_key: 'TIME-24', local_key: 'NAC-61', owner_member_id: 2 })),
        'GET /api/cards/TIME-24': detail(story),
      }))
      wrap(ui, '/card/PRD-1')
      const link = await screen.findByRole('link', { name: 'TIME-24' })
      expect(link).toHaveAttribute('href', '/historia/TIME-24')
      expect(await screen.findByText(/Recuperar senha/, { selector: 'p *, p' })).toBeInTheDocument()
      expect(screen.getByText(/^Implementa/)).toHaveTextContent('Implementa TIME-24 · Recuperar senha')
      expect(screen.queryByRole('button', { name: 'Trazer para o backlog' })).toBeNull()
    })
    it('avulso traz para o backlog', async () => {
      const f = mockFetch(avulsoRoutes({ 'POST /api/cards/PRD-1/backlog': { body: card({ is_item: true }) } }))
      wrap(ui, '/card/PRD-1')
      await userEvent.click(await screen.findByRole('button', { name: 'Trazer para o backlog' }))
      await waitFor(() => expect(f.mock.calls.some((c) => c[0] === '/api/cards/PRD-1/backlog' && (c[1] as RequestInit).method === 'POST')).toBe(true))
    })
    it('avulso liga a uma história só ao clicar em Ligar, com itens abertos sem repetir', async () => {
      const f = mockFetch(avulsoRoutes({ 'PATCH /api/cards/PRD-1': { body: card() } }))
      wrap(ui, '/card/PRD-1')
      const sel = await screen.findByLabelText('Ligar a uma história')
      await waitFor(() => expect(within(sel).getAllByRole('option').map((o) => o.getAttribute('value'))).toEqual(['', 'TIME-24', 'TIME-25', 'TIME-30']))
      const ligar = screen.getByRole('button', { name: 'Ligar' })
      expect(ligar).toBeDisabled()
      await userEvent.selectOptions(sel, 'TIME-25')
      expect(bodies(f, 'PATCH')).toEqual([])
      await userEvent.click(ligar)
      await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ story_key: 'TIME-25' }]))
    })
    it('mostra o erro do servidor ao ligar', async () => {
      mockFetch(avulsoRoutes({ 'PATCH /api/cards/PRD-1': () => ({ status: 409, body: { error: 'a história já foi aceita' } }) }))
      wrap(ui, '/card/PRD-1')
      const sel = await screen.findByLabelText('Ligar a uma história')
      await screen.findByRole('option', { name: /TIME-24/ })
      await userEvent.selectOptions(sel, 'TIME-24')
      await userEvent.click(screen.getByRole('button', { name: 'Ligar' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('a história já foi aceita')
    })
    it('sem editar_backlog não mostra as ações', async () => {
      mockFetch(avulsoRoutes({ 'GET /api/me': { ...beto, can: [] } }))
      wrap(ui, '/card/PRD-1')
      await screen.findByLabelText('Título')
      expect(screen.queryByRole('button', { name: 'Trazer para o backlog' })).toBeNull()
      expect(screen.queryByLabelText('Ligar a uma história')).toBeNull()
    })
  })
})
