import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Backlog } from './Backlog'
import { ana, beto, gate, mockFetch, wrap } from '../testutil'
import type { Action, BacklogRow, BacklogView } from '../types'
import { CAN_MEMBRO } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const checks = (ok: boolean) => [
  { label: 'Objetivo preenchido', ok }, { label: 'Pelo menos um critério de aceite', ok },
  { label: 'Estimativa', ok }, { label: 'Projeto do time escolhido', ok },
]
const row = (key: string, o: Partial<BacklogRow> = {}, ok = true): BacklogRow => ({
  key, type: 'historia', title: `Título ${key}`, goal: 'g', epic: null, points: 3, assignee_id: 2, project_id: 1,
  ready: ok ? { ready: true, text: 'pronta', tone: 'verde', checks: checks(true) } : { ready: false, text: 'falta critério de aceite', tone: 'amarela', checks: checks(false) },
  created_by: 1, created_origin: 'web', created_via: '', backlog_by: 1, owner_name: '', ...o,
})
const view = (o: Partial<BacklogView> = {}): BacklogView => ({
  planned: { sprint: { id: 4, number: 15, name: 'Sprint 15', goal: 'Entregar o login', state: 'planejado' }, items: [row('TIME-1'), row('TIME-2', { points: 5 })] },
  active: null,
  backlog: [row('TIME-3'), row('TIME-4', { points: null }, false), row('TIME-5')],
  summary: { count: 3, points: 6, ready: 2 }, origins: ['Web do time'], velocity: null, ...o,
})
const me = (can: Action[] = CAN_MEMBRO) => ({ ...beto, can })
function routes(v: BacklogView = view(), extra: Record<string, unknown> = {}, can?: Action[]) {
  return {
    'GET /api/me': me(can), 'GET /api/members': [ana, beto], 'GET /api/backlog': v,
    'POST /api/backlog/move': { status: 204 }, ...extra,
  }
}
const bodyOf = (f: ReturnType<typeof mockFetch>, call: string) => {
  const c = f.mock.calls.find((x) => `${x[1]?.method ?? 'GET'} ${x[0]}` === call)
  return c ? JSON.parse(c[1]!.body as string) : undefined
}

describe('Backlog', () => {
  it('mostra o sprint planejado sem datas e a capacidade sem velocidade', async () => {
    mockFetch(routes())
    wrap(<Backlog />)
    expect(await screen.findByText('Sprint 15 · próximo')).toBeInTheDocument()
    expect(screen.getByText('8 pts · sem velocidade medida ainda')).toBeInTheDocument()
    expect(screen.getByText(/Arraste histórias para o Sprint 15\./)).toBeInTheDocument()
    expect(screen.getByDisplayValue('Entregar o login')).toBeInTheDocument()
    expect(screen.getByText('3 histórias · 6 pts estimados · 2 prontas')).toBeInTheDocument()
    expect(screen.getByText('Produto escreve no assistente que preferir. O Cockpit recebe pelo conector MCP ou pelo markdown colado, e a história entra aqui com a origem anotada.')).toBeInTheDocument()
    expect(screen.getByText('Web do time')).toBeInTheDocument()
    expect(screen.queryByText(/dez|nov|\d{4}-\d{2}/)).toBeNull()
  })
  it('Iniciar sprint fica desabilitado com sprint ativo e mostra a dica', async () => {
    mockFetch(routes(view({ active: { number: 14 } })))
    wrap(<Backlog />)
    expect(await screen.findByRole('button', { name: 'Iniciar sprint' })).toBeDisabled()
    expect(screen.getByText('encerre o Sprint 14 antes')).toBeInTheDocument()
  })
  it('Iniciar sprint chama o start', async () => {
    const f = mockFetch(routes(view(), { 'POST /api/sprints/4/start': { body: {} } }))
    wrap(<Backlog />)
    await userEvent.click(await screen.findByRole('button', { name: 'Iniciar sprint' }))
    await waitFor(() => expect(f).toHaveBeenCalledWith('/api/sprints/4/start', expect.objectContaining({ method: 'POST' })))
  })
  it('menu ⋯ move para o sprint com before/after certos', async () => {
    const f = mockFetch(routes())
    wrap(<Backlog />)
    await userEvent.click(await screen.findByRole('button', { name: 'Ações de TIME-3' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Mover para o Sprint 15' }))
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-3', sprint_id: 4, after_key: 'TIME-2' }))
  })
  it('Subir chama move com before_key do vizinho de cima', async () => {
    const f = mockFetch(routes())
    wrap(<Backlog />)
    await userEvent.click(await screen.findByRole('button', { name: 'Ações de TIME-4' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Subir' }))
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-4', before_key: 'TIME-3' }))
  })
  it('Descer, topo e fim usam os vizinhos certos', async () => {
    const f = mockFetch(routes())
    wrap(<Backlog />)
    const abre = async (k: string, item: string) => {
      await userEvent.click(await screen.findByRole('button', { name: `Ações de ${k}` }))
      await userEvent.click(screen.getByRole('menuitem', { name: item }))
    }
    await abre('TIME-4', 'Descer')
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-4', after_key: 'TIME-5' }))
    f.mockClear()
    await abre('TIME-4', 'Para o topo')
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-4', before_key: 'TIME-3' }))
    f.mockClear()
    await abre('TIME-4', 'Para o fim')
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-4', after_key: 'TIME-5' }))
    f.mockClear()
    await abre('TIME-2', 'Voltar ao backlog')
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-2', after_key: 'TIME-5' }))
  })
  it('arrastar do backlog para o sprint chama move', async () => {
    const f = mockFetch(routes())
    wrap(<Backlog />)
    const alvo = await screen.findByRole('article', { name: 'TIME-2' })
    fireEvent.dragStart(await screen.findByRole('article', { name: 'TIME-3' }))
    fireEvent.drop(alvo)
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-3', sprint_id: 4, after_key: 'TIME-1' }))
  })
  it('soltar na área do sprint vai para o fim; reordenar no backlog usa before_key', async () => {
    const f = mockFetch(routes())
    wrap(<Backlog />)
    fireEvent.dragStart(await screen.findByRole('article', { name: 'TIME-5' }))
    fireEvent.drop(screen.getByRole('region', { name: 'Sprint 15 · próximo' }))
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-5', sprint_id: 4, after_key: 'TIME-2' }))
    f.mockClear()
    fireEvent.dragStart(screen.getByRole('article', { name: 'TIME-5' }))
    fireEvent.drop(screen.getByRole('article', { name: 'TIME-3' }))
    await waitFor(() => expect(bodyOf(f, 'POST /api/backlog/move')).toEqual({ key: 'TIME-5', before_key: 'TIME-3' }))
  })
  it('Só prontas para sprint filtra as linhas', async () => {
    mockFetch(routes())
    wrap(<Backlog />)
    const b = await screen.findByRole('button', { name: 'Só prontas para sprint' })
    expect(b).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('article', { name: 'TIME-4' })).toBeInTheDocument()
    await userEvent.click(b)
    expect(b).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByRole('article', { name: 'TIME-4' })).toBeNull()
    expect(screen.getByRole('article', { name: 'TIME-3' })).toBeInTheDocument()
  })
  it('pontos manuais salvam pelo PATCH', async () => {
    const f = mockFetch(routes(view(), { 'PATCH /api/cards/TIME-4': { body: {} } }))
    wrap(<Backlog />)
    await userEvent.click(await screen.findByRole('article', { name: 'TIME-4' }))
    const painel = screen.getByRole('complementary', { name: 'Refinamento' })
    const campo = within(painel).getByLabelText('Pontos')
    await userEvent.type(campo, '8')
    await userEvent.click(within(painel).getByRole('button', { name: 'Salvar pontos' }))
    await waitFor(() => expect(bodyOf(f, 'PATCH /api/cards/TIME-4')).toEqual({ points: 8 }))
    expect(within(painel).getByRole('button', { name: 'Pedir estimativa ao agente do responsável' })).toBeDisabled()
  })
  it('sem planejar_sprint em can não mostra Planejar o próximo sprint', async () => {
    mockFetch(routes(view({ planned: null }), {}, CAN_MEMBRO.filter((a) => a !== 'planejar_sprint')))
    wrap(<Backlog />)
    await screen.findByText('3 histórias · 6 pts estimados · 2 prontas')
    expect(screen.queryByRole('button', { name: 'Planejar o próximo sprint' })).toBeNull()
  })
  it('Planejar fica desabilitado com envio pendente', async () => {
    const g = gate()
    const f = mockFetch(routes(view({ planned: null }), { 'POST /api/sprints': async () => { await g.wait; return { status: 201, body: {} } } }))
    wrap(<Backlog />)
    const b = await screen.findByRole('button', { name: 'Planejar o próximo sprint' })
    await userEvent.click(b)
    await waitFor(() => expect(b).toBeDisabled())
    await userEvent.click(b)
    expect(f.mock.calls.filter((c) => c[0] === '/api/sprints')).toHaveLength(1)
    g.release()
  })
  it('sem editar_backlog não há arrastar nem menu', async () => {
    mockFetch(routes(view(), {}, ['estimar']))
    wrap(<Backlog />)
    const a = await screen.findByRole('article', { name: 'TIME-3' })
    expect(a).not.toHaveAttribute('draggable', 'true')
    expect(screen.queryByRole('button', { name: 'Ações de TIME-3' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'Nova história' })).toBeNull()
  })
  it('monta com as classes do layout que empilha no celular', async () => {
    mockFetch(routes())
    const { container } = wrap(<Backlog />)
    const a = await screen.findByRole('article', { name: 'TIME-3' })
    expect(container.querySelector('.team-backlog')).not.toBeNull()
    expect(a).toHaveClass('team-backlog-row')
    expect(a.style.gridTemplateColumns).toBe('')
  })
  it('a linha abre o Refinamento pelo teclado', async () => {
    mockFetch(routes())
    wrap(<Backlog />)
    const a = await screen.findByRole('article', { name: 'TIME-4' })
    expect(a).toHaveAttribute('tabindex', '0')
    a.focus()
    await userEvent.keyboard('{Enter}')
    const painel = screen.getByRole('complementary', { name: 'Refinamento' })
    expect(within(painel).getByText('Pronta para sprint quando')).toBeInTheDocument()
    expect(within(painel).getByText('Título TIME-4')).toBeInTheDocument()
    expect(within(painel).getByText('Pelo menos um critério de aceite')).toBeInTheDocument()
    expect(a).toHaveAttribute('aria-current', 'true')
    const b = screen.getByRole('article', { name: 'TIME-3' })
    b.focus()
    await userEvent.keyboard(' ')
    expect(within(painel).getByText('Título TIME-3')).toBeInTheDocument()
    expect(b).toHaveAttribute('aria-current', 'true')
    expect(a).not.toHaveAttribute('aria-current')
  })
})
