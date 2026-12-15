import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TrelloSettings } from './TrelloSettings'
import type { PlatformAccount, Project, TrelloPlan, TrelloState } from '../../api/types'

type Reply = unknown | { status: number; body: unknown }
function mock(routes: Record<string, Reply | ((body: unknown) => Reply)>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    let r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (typeof r === 'function') r = (r as (b: unknown) => Reply)(JSON.parse(init?.body ?? '{}'))
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    if (r && typeof r === 'object' && 'status' in r && 'body' in r) {
      const o = r as { status: number; body: unknown }
      return o.status === 204 ? new Response(null, { status: 204 }) : new Response(JSON.stringify(o.body), { status: o.status })
    }
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && u === url).map(([, i]) => JSON.parse(i?.body ?? '{}'))

const projects: Project[] = [
  { id: 10, name: 'turing-back', path: '/w/turing-back', capture: true, base_branch: '', parent_id: null, company_id: 4, kind: 'repo' },
]
const acc = (o: Partial<PlatformAccount> = {}): PlatformAccount => ({
  id: 2, provider: 'trello', name: 'pessoal', login: 'octo', hint: 'wxyz', storage: 'keychain',
  checked_at: null, check_error: '', created_at: '2026-12-08T09:00:00Z', companies: [], projects: [10], ...o,
})
const ACCOUNTS = '/api/platform-accounts'
const STATE = '/api/projects/10/trello'

const unlinked: TrelloState = { connected: false, board: null, lists: [], members: [], linked: 0 }
const linked = (o: Partial<TrelloState> = {}): TrelloState => ({
  connected: true,
  board: {
    project_id: 10, account_id: 2, board_id: 'b1', board_name: 'Sprint', send_enabled: false, dry_run: true,
    conflict: 'cockpit', conflict_column: '', conflict_text: '', conflict_people: '', imported_at: null,
  },
  lists: [
    { project_id: 10, list_id: 'l1', name: 'A fazer', column: 'backlog', primary: true, closed: false },
    { project_id: 10, list_id: 'l2', name: 'Ideias', column: 'backlog', primary: false, closed: false },
    { project_id: 10, list_id: 'l3', name: 'Arquivo morto', column: null, primary: false, closed: false },
  ],
  members: [{ project_id: 10, member_id: 'm1', username: 'ana', full_name: 'Ana Souza', assignee: 'Ana' }],
  linked: 0,
  ...o,
})
const plan: TrelloPlan = {
  cards: [{
    trello_card_id: 'c1', list_id: 'l1', short_link: 'abc', title: 'Cartão', goal: '', done_when: '', due_at: null,
    assignee: 'Ana', column: 'backlog', type: 'task', priority: 'media', labels: [], warnings: ['Prioridade: urgentissima ignorada'],
  }],
  skipped: [{ trello_card_id: 'c2', title: 'Cartão da lista pendente', reason: 'lista sem destino' }],
  by_column: { backlog: 3, em_andamento: 1 },
}

function show(list: Project[] = projects) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><TrelloSettings projects={list} /></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

describe('TrelloSettings', () => {
  it('mostra a conta e o quadro para conectar', async () => {
    const fn = mock({
      [ACCOUNTS]: [acc(), acc({ id: 3, name: 'outra', projects: [] }), acc({ id: 4, provider: 'github', name: 'gh' })],
      [STATE]: unlinked,
      '/api/platform-accounts/2/trello/boards': [{ id: 'b1', name: 'Sprint' }, { id: 'b2', name: 'Roadmap' }],
      [`PUT ${STATE}`]: linked(),
    })
    show()
    const conta = await screen.findByLabelText('Conta do Trello')
    expect(within(conta).getAllByRole('option').map((o) => o.textContent)).toEqual(['pessoal'])
    const quadro = await screen.findByLabelText('Quadro')
    await waitFor(() => expect(within(quadro).getByRole('option', { name: 'Roadmap' })).toBeInTheDocument())
    fireEvent.change(quadro, { target: { value: 'b2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Conectar' }))
    await waitFor(() => expect(calls(fn, 'PUT', STATE)).toEqual([{ account_id: 2, board_id: 'b2' }]))
    expect(await screen.findByText('Sprint')).toBeInTheDocument()
  })

  it('sem conta atribuída explica e leva para Contas', async () => {
    mock({ [ACCOUNTS]: [acc({ projects: [] }), acc({ id: 4, provider: 'github', name: 'gh', projects: [10] })], [STATE]: unlinked })
    show()
    expect(await screen.findByText(/Nenhuma conta do Trello está atribuída a este projeto/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Abrir Contas' })).toHaveAttribute('href', '#contas')
    expect(screen.queryByRole('button', { name: 'Conectar' })).toBeNull()
  })

  it('mostra a proposta de de:para e salva o mapa', async () => {
    const fn = mock({ [ACCOUNTS]: [acc()], [STATE]: linked(), [`PUT ${STATE}/map`]: linked() })
    show()
    const row = await screen.findByRole('row', { name: /Arquivo morto/ })
    const sel = within(row).getByLabelText('Coluna de Arquivo morto')
    expect(within(sel).getByRole('option', { name: 'Sem destino' })).toBeInTheDocument()
    expect(sel).toHaveValue('')
    fireEvent.change(sel, { target: { value: 'revisao' } })
    expect(within(screen.getByRole('row', { name: /A fazer/ })).getByRole('button', { name: 'Principal de A fazer' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.change(screen.getByLabelText('Responsável de Ana Souza'), { target: { value: 'Ana Maria' } })
    fireEvent.change(screen.getByLabelText('Texto'), { target: { value: 'trello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar mapa' }))
    await waitFor(() => expect(calls(fn, 'PUT', `${STATE}/map`)).toHaveLength(1))
    expect(calls(fn, 'PUT', `${STATE}/map`)[0]).toEqual({
      lists: [
        { list_id: 'l1', column: 'backlog', primary: true },
        { list_id: 'l2', column: 'backlog', primary: false },
        { list_id: 'l3', column: 'revisao', primary: false },
      ],
      members: [{ member_id: 'm1', assignee: 'Ana Maria' }],
      conflict: { default: 'cockpit', column: '', text: 'trello', people: '' },
    })
    expect(screen.getByText('A prioridade só passa a valer quando o Trello for lido de volta (fatia 3)')).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Envio ao Trello' })).toBeDisabled()
    expect(screen.getByRole('checkbox', { name: 'Envio ao Trello' })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Ensaio' })).toBeChecked()
    expect(screen.getAllByText('Chega na próxima fatia')).toHaveLength(2)
  })

  it('não deixa duas principais na mesma coluna', async () => {
    mock({ [ACCOUNTS]: [acc()], [STATE]: linked() })
    show()
    const a = await screen.findByRole('button', { name: 'Principal de A fazer' })
    const b = screen.getByRole('button', { name: 'Principal de Ideias' })
    expect(a).toHaveAttribute('aria-pressed', 'true')
    expect(b).toHaveAttribute('aria-pressed', 'false')
    fireEvent.click(b)
    expect(b).toHaveAttribute('aria-pressed', 'true')
    expect(a).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('button', { name: 'Principal de Arquivo morto' })).toBeDisabled()
  })

  it('mover a lista principal para uma coluna que já tem principal não duplica', async () => {
    const fn = mock({ [ACCOUNTS]: [acc()], [STATE]: linked(), [`PUT ${STATE}/map`]: linked() })
    show()
    fireEvent.change(await screen.findByLabelText('Coluna de Arquivo morto'), { target: { value: 'revisao' } })
    fireEvent.click(screen.getByRole('button', { name: 'Principal de Arquivo morto' }))
    fireEvent.change(screen.getByLabelText('Coluna de A fazer'), { target: { value: 'revisao' } })
    expect(screen.getByRole('button', { name: 'Principal de A fazer' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('button', { name: 'Principal de Arquivo morto' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(screen.getByRole('button', { name: 'Salvar mapa' }))
    await waitFor(() => expect(calls(fn, 'PUT', `${STATE}/map`)).toHaveLength(1))
    const lists = (calls(fn, 'PUT', `${STATE}/map`)[0] as { lists: { list_id: string; column: string; primary: boolean }[] }).lists
    expect(lists.filter((l) => l.column === 'revisao' && l.primary).map((l) => l.list_id)).toEqual(['l3'])
    expect(lists.find((l) => l.list_id === 'l1')).toEqual({ list_id: 'l1', column: 'revisao', primary: false })
  })

  it('importar só habilita depois de pré-visualizar', async () => {
    const fn = mock({ [ACCOUNTS]: [acc()], [STATE]: linked(), [`POST ${STATE}/preview`]: plan, [`POST ${STATE}/import`]: { created: 4, skipped: 1 } })
    show()
    const importar = await screen.findByRole('button', { name: 'Importar' })
    expect(importar).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Pré-visualizar' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Importar' })).toBeEnabled())
    fireEvent.click(screen.getByRole('button', { name: 'Importar' }))
    await waitFor(() => expect(calls(fn, 'POST', `${STATE}/import`)).toHaveLength(1))
    expect(await screen.findByText('4 cards criados, 1 pulado.')).toBeInTheDocument()
  })

  it('pré-visualização mostra contagens, pulados e avisos', async () => {
    mock({ [ACCOUNTS]: [acc()], [STATE]: linked(), [`POST ${STATE}/preview`]: plan })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Pré-visualizar' }))
    const box = await screen.findByRole('region', { name: 'Pré-visualização' })
    expect(within(box).getByText('Backlog: 3')).toBeInTheDocument()
    expect(within(box).getByText('Em andamento: 1')).toBeInTheDocument()
    expect(within(box).getByText(/Cartão da lista pendente/)).toBeInTheDocument()
    expect(within(box).getByText(/lista sem destino/)).toBeInTheDocument()
    expect(within(box).getByText(/Prioridade: urgentissima ignorada/)).toBeInTheDocument()
  })

  it('mostra o erro do servidor em português', async () => {
    mock({
      [ACCOUNTS]: [acc()], [STATE]: linked(),
      [`POST ${STATE}/preview`]: { status: 502, body: { error: 'o Trello recusou o token' } },
    })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Pré-visualizar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('o Trello recusou o token')
  })

  it('desconectar pede confirmação', async () => {
    const fn = mock({ [ACCOUNTS]: [acc()], [STATE]: linked(), [`DELETE ${STATE}`]: { status: 204, body: null } })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Desconectar' }))
    expect(calls(fn, 'DELETE', STATE)).toHaveLength(0)
    const grupo = screen.getByRole('group', { name: /Confirmar remoção/ })
    fireEvent.click(within(grupo).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('group', { name: /Confirmar remoção/ })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Desconectar' }))
    fireEvent.click(within(screen.getByRole('group', { name: /Confirmar remoção/ })).getByRole('button', { name: 'Confirmar remoção' }))
    await waitFor(() => expect(calls(fn, 'DELETE', STATE)).toHaveLength(1))
  })

  it('lista nova trazida pela pré-visualização aparece como Sem destino e entra no Salvar mapa', async () => {
    let previewed = false
    const nova = { project_id: 10, list_id: 'l9', name: 'Lista nova', column: null, primary: false, closed: false }
    const fn = mock({
      [ACCOUNTS]: [acc()],
      [STATE]: () => (previewed ? linked({ lists: [...linked().lists, nova] }) : linked()),
      [`POST ${STATE}/preview`]: () => { previewed = true; return plan },
      [`PUT ${STATE}/map`]: linked(),
    })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Pré-visualizar' }))
    const row = await screen.findByRole('row', { name: /Lista nova/ })
    expect(within(row).getByLabelText('Coluna de Lista nova')).toHaveValue('')
    fireEvent.change(screen.getByLabelText('Texto'), { target: { value: 'trello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar mapa' }))
    await waitFor(() => expect(calls(fn, 'PUT', `${STATE}/map`)).toHaveLength(1))
    expect(calls(fn, 'PUT', `${STATE}/map`)[0].lists).toContainEqual({ list_id: 'l9', column: null, primary: false })
  })

  it('não oferece grupo sem pasta no seletor de projeto', async () => {
    mock({ [ACCOUNTS]: [acc()], [STATE]: unlinked })
    const grupo: Project = { id: 11, name: 'loja', path: '', capture: true, base_branch: '', parent_id: null, kind: 'group' }
    const grupoComPasta: Project = { id: 12, name: 'oficina', path: '/w/oficina', capture: true, base_branch: '', parent_id: null, kind: 'group' }
    show([grupo, ...projects, grupoComPasta])
    const sel = await screen.findByLabelText('Projeto')
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['turing-back', 'oficina'])
  })
})
