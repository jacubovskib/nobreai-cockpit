import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Board } from './Board'

function mock(routes: Record<string, unknown>) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const r = routes[url]
    return r === undefined ? new Response('{}', { status: 404 }) : new Response(JSON.stringify(r), { status: 200 })
  }))
}
function wrap(ui: React.ReactNode, at: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}>{ui}</MemoryRouter></QueryClientProvider>)
}
afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers() })

const ago = (h: number) => new Date(Date.now() - h * 3600000).toISOString()
const card = (o: object) => ({
  id: 1, key: 'NAC-1', title: 'x', goal: '', done_when: '', where_stopped: '', column: 'backlog', project_id: 1,
  agent: '', session_count: 0, live: false, pid_dead_at: null, last_activity_at: null,
  totals: { cost_usd: 0, unpriced: false }, readiness: { met: 0, total: 5, ready: false },
  signal: '', signal_since: null, ...o,
})
const routes = {
  '/api/projects': [{ id: 1, name: 'api', path: '/w/api', capture: true }, { id: 2, name: 'web', path: '/w/web', capture: true }],
  '/api/cards': [
    card({ id: 1, key: 'NAC-1', title: 'Card parado', column: 'em_andamento', project_id: 1, signal: 'parado', signal_since: ago(50), last_activity_at: ago(50) }),
    card({ id: 2, key: 'NAC-2', title: 'Card revisão', column: 'revisao', project_id: 1, signal: 'aguardando_revisao', signal_since: ago(73) }),
    card({ id: 3, key: 'NAC-3', title: 'Card do web', column: 'backlog', project_id: 2 }),
  ],
}

describe('Board por projeto', () => {
  it('card do time mostra PRD-3 e o selo', async () => {
    mock({ ...routes, '/api/cards': [card({ id: 9, key: 'NAC-35', title: 'Card do time', team_key: 'PRD-3' })] })
    wrap(<Board />, '/board')
    const key = await screen.findByTestId('card-key')
    expect(key).toHaveTextContent('PRD-3')
    expect(key).toHaveAttribute('title', 'NAC-35')
    expect(screen.getByText('do time')).toBeInTheDocument()
  })
  it('em Todos mostra os 3 cards com a etiqueta do projeto', async () => {
    mock(routes)
    wrap(<Board />, '/board')
    expect(await screen.findByText('Card parado')).toBeInTheDocument()
    expect(screen.getByText('Card revisão')).toBeInTheDocument()
    expect(screen.getByText('Card do web')).toBeInTheDocument()
    expect(screen.getAllByText('api')).toHaveLength(2)
    expect(screen.getAllByText('web')).toHaveLength(1)
  })
  it('mostra o sinal de cada card, sem chamar revisão de parado', async () => {
    mock(routes)
    wrap(<Board />, '/board')
    await screen.findByText('Card parado')
    expect(screen.getByText('parado há 2 dias')).toBeInTheDocument()
    const rev = screen.getByRole('article', { name: /NAC-2/ })
    expect(rev).toHaveTextContent('aguardando revisão há 3 dias')
    expect(rev).not.toHaveTextContent(/parado/)
    expect(screen.getByRole('article', { name: /NAC-1/ })).not.toHaveTextContent('sem sessão')
  })
  it('card manual mostra o selo com a pessoa, sem aviso de sessão', async () => {
    mock({ ...routes, '/api/cards': [card({ column: 'em_andamento', manual: true, assignee: 'ana', last_activity_at: ago(1) })] })
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-1/ })
    expect(within(art).getByText('manual · ana')).toBeInTheDocument()
    expect(art).not.toHaveTextContent('sem sessão')
    expect(within(art).queryByText('@ana')).toBeNull()
  })
  it('card manual sem pessoa mostra só "manual"', async () => {
    mock({ ...routes, '/api/cards': [card({ column: 'em_andamento', manual: true })] })
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-1/ })
    expect(within(art).getByText('manual')).toBeInTheDocument()
    expect(art).not.toHaveTextContent('sem sessão')
  })
  it('processo morto não é manual', async () => {
    mock({ ...routes, '/api/cards': [card({ column: 'em_andamento', manual: false, live: false, pid_dead_at: ago(1) })] })
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-1/ })
    expect(art).toHaveTextContent('processo encerrado há 60 min')
    expect(within(art).queryByText(/^manual/)).toBeNull()
  })
  it('o painel do card manual mostra o selo com a pessoa', async () => {
    mock({ ...routes, '/api/cards': [card({ column: 'em_andamento', manual: true, assignee: 'ana' })] })
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-1/ })
    fireEvent.click(art)
    const drawer = screen.getByRole('complementary', { name: 'Detalhes do card NAC-1' })
    expect(within(drawer).getByText('manual · ana')).toBeInTheDocument()
  })
  it('ignora ?projeto= da sidebar e filtra pelo listbox de Projeto no Board', async () => {
    mock(routes)
    wrap(<Board />, '/board?projeto=2')
    expect(await screen.findByText('Card do web')).toBeInTheDocument()
    expect(screen.getByText('Card parado')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Filtrar por projeto' }))
    fireEvent.click(screen.getByRole('option', { name: 'web' }))
    expect(screen.getByText('Card do web')).toBeInTheDocument()
    expect(screen.queryByText('Card parado')).toBeNull()
    expect(screen.queryByText('Card revisão')).toBeNull()
  })
  it('o link do card leva o projeto escolhido', async () => {
    mock(routes)
    wrap(<Board />, '/board?projeto=2')
    const link = await screen.findByRole('link', { name: 'Card do web' })
    expect(link).toHaveAttribute('href', '/cards/NAC-3?projeto=2')
  })
  it('mostra "branch integrada" em card não concluído', async () => {
    mock({
      ...routes,
      '/api/cards': [
        card({ id: 1, key: 'NAC-1', title: 'Card ativo', column: 'em_andamento', branch_merged_at: ago(1) }),
        card({ id: 2, key: 'NAC-2', title: 'Card pronto', column: 'concluido', branch_merged_at: ago(1) }),
      ],
    })
    wrap(<Board />, '/board')
    await screen.findByText('Card ativo')
    expect(screen.getByRole('article', { name: /NAC-1/ })).toHaveTextContent('branch integrada')
    expect(screen.getByRole('article', { name: /NAC-2/ })).not.toHaveTextContent('branch integrada')
  })
})

describe('Board com família', () => {
  const fam = {
    '/api/projects': [
      { id: 1, name: 'loja', path: '/w/loja', capture: true, parent_id: null },
      { id: 2, name: 'web', path: '/w/loja/web', capture: true, parent_id: 1 },
    ],
    '/api/cards': [
      card({ id: 1, key: 'NAC-1', title: 'Card do pai', project_id: 1 }),
      card({ id: 2, key: 'NAC-2', title: 'Card do app', project_id: 2 }),
    ],
  }
  it('parent filter shows children cards', async () => {
    mock(fam)
    wrap(<Board />, '/board?projeto=1')
    expect(await screen.findByText('Card do pai')).toBeInTheDocument()
    expect(screen.getByText('Card do app')).toBeInTheDocument()
    expect(screen.getByText('loja › web')).toBeInTheDocument()
  })
  it('child project filter via listbox hides parent cards', async () => {
    mock(fam)
    wrap(<Board />, '/board')
    expect(await screen.findByText('Card do pai')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Filtrar por projeto' }))
    fireEvent.click(screen.getByRole('option', { name: 'loja › web' }))
    expect(screen.getByText('Card do app')).toBeInTheDocument()
    expect(screen.queryByText('Card do pai')).toBeNull()
  })
})

describe('Board marcas e sinais', () => {
  it('mostra as marcas do card', async () => {
    mock({
      ...routes,
      '/api/cards': [
        card({ id: 1, key: 'NAC-1', title: 'Limite', column: 'pausado', pause_reason: 'limite de custo' }),
        card({ id: 2, key: 'NAC-2', title: 'Incompleto', column: 'pausado', handoff_incomplete: true }),
        card({ id: 3, key: 'NAC-3', title: 'Completo', column: 'pausado', handoff_incomplete: true, readiness: { met: 5, total: 5, ready: true } }),
      ],
    })
    wrap(<Board />, '/board')
    await screen.findByText('Limite')
    expect(screen.getAllByText('pausado por limite de custo')).toHaveLength(1)
    expect(screen.getAllByText('handoff incompleto')).toHaveLength(1)
  })

  it('mostra os sinais de pausa', async () => {
    mock({
      ...routes,
      '/api/cards': [
        card({ id: 1, key: 'NAC-1', title: 'A', column: 'pausado', signal: 'bloqueado', signal_since: ago(2), blocked_by: 'NAC-4' }),
        card({ id: 2, key: 'NAC-2', title: 'B', column: 'pausado', signal: 'pronto_para_retomar', signal_since: ago(2), blocked_by: 'NAC-4' }),
        card({ id: 3, key: 'NAC-3', title: 'C', column: 'pausado', signal: 'aguardando_voce', signal_since: ago(3) }),
      ],
    })
    wrap(<Board />, '/board')
    expect(await screen.findByText('bloqueado por NAC-4')).toBeInTheDocument()
    expect(screen.getByText('pronto para retomar (NAC-4 concluído)')).toBeInTheDocument()
    expect(screen.getByText(/aguardando você há/)).toBeInTheDocument()
  })
})

describe('Board tipos e hierarquia', () => {
  const t = (cost: number) => ({ cost_usd: cost, unpriced: false, credits: 0 })
  const base = { type: 'tarefa', parent_id: null, priority: 'media', points: null, labels: [], parent_key: '', parent_title: '', children: null, tree_totals: null, waiting_on_you: false, waiting_reason: '' }
  const tree = {
    '/api/projects': routes['/api/projects'],
    '/api/cards': [
      card({ ...base, id: 10, key: 'NAC-10', title: 'Checkout novo', type: 'epico', column: 'em_andamento', totals: t(0), tree_totals: t(12.5), children: { total: 7, done: 4 }, readiness: { met: 0, total: 0, ready: false, items: [] } }),
      card({ ...base, id: 11, key: 'NAC-11', title: 'Tela de pagamento', parent_id: 10, parent_key: 'NAC-10', parent_title: 'Checkout novo', points: 3, priority: 'alta', labels: ['frontend'], waiting_on_you: true, waiting_reason: 'revisão' }),
      card({ ...base, id: 12, key: 'NAC-12', title: 'Tarefa solta' }),
    ],
  }
  it('épico mostra progresso e custo da árvore, sem handoff nem aviso de sessão', async () => {
    mock(tree)
    wrap(<Board />, '/board')
    const epic = await screen.findByRole('article', { name: /NAC-10/ })
    expect(epic).toHaveTextContent('4/7')
    expect(epic).toHaveTextContent('12,50')
    expect(epic).not.toHaveTextContent('para handoff')
    expect(epic).not.toHaveTextContent('sem sessão')
  })
  it('filha mostra o chip do épico, pontos, prioridade e labels', async () => {
    mock(tree)
    wrap(<Board />, '/board')
    const child = await screen.findByRole('article', { name: /NAC-11/ })
    expect(within(child).getByRole('link', { name: '◆ Checkout novo' })).toHaveAttribute('href', '/cards/NAC-10')
    expect(child).toHaveTextContent('3 pts')
    expect(child).toHaveTextContent('Alta')
    expect(child).toHaveTextContent('frontend')
  })
  it('tarefa média sem pai, no backlog e sem sessão, mostra só chave e título', async () => {
    mock(tree)
    wrap(<Board />, '/board')
    const plain = await screen.findByRole('article', { name: /NAC-12/ })
    expect(plain).toHaveTextContent('NAC-12')
    expect(plain).toHaveTextContent('Tarefa solta')
    expect(plain).not.toHaveTextContent(/\d sess/)
    expect(plain).not.toHaveTextContent('US$')
    expect(plain).not.toHaveTextContent(/handoff|contexto/)
    expect(within(plain).queryByRole('img')).toBeNull()
    expect(plain).not.toHaveTextContent('pts')
    expect(plain).not.toHaveTextContent('● Tarefa')
  })
  it('Esperando você mostra a contagem e filtra, e o filtro de épico vem da URL', async () => {
    mock(tree)
    wrap(<Board />, '/board')
    const btn = await screen.findByRole('button', { name: 'Esperando você · 1' })
    fireEvent.click(btn)
    expect(screen.queryByText('Tarefa solta')).toBeNull()
    expect(screen.getByText('Tela de pagamento')).toBeInTheDocument()
  })
  it('?epico=none esconde épico e filhas', async () => {
    mock(tree)
    wrap(<Board />, '/board?epico=none')
    expect(await screen.findByText('Tarefa solta')).toBeInTheDocument()
    expect(screen.queryByText('Checkout novo')).toBeNull()
    expect(screen.queryByText('Tela de pagamento')).toBeNull()
  })
  it('épico de um grupo aparece quando a filha de um sub-projeto está visível', async () => {
    mock({
      '/api/projects': [
        { id: 1, name: 'loja', path: '', capture: true, parent_id: null, kind: 'group' },
        { id: 2, name: 'web', path: '/w/loja/web', capture: true, parent_id: 1 },
      ],
      '/api/cards': [
        card({ ...base, id: 10, key: 'NAC-10', title: 'Épico do grupo', type: 'epico', project_id: 1, children: { total: 1, done: 0 }, tree_totals: t(1) }),
        card({ ...base, id: 11, key: 'NAC-11', title: 'Filha do web', project_id: 2, parent_id: 10, parent_key: 'NAC-10', parent_title: 'Épico do grupo' }),
      ],
    })
    wrap(<Board />, '/board?projeto=2')
    expect(await screen.findByRole('article', { name: /NAC-10/ })).toBeInTheDocument()
  })
  it('o select de épico oferece o épico de outro projeto cujas filhas estão visíveis', async () => {
    mock({
      '/api/projects': [
        { id: 1, name: 'api', path: '/w/api', capture: true, parent_id: null },
        { id: 2, name: 'web', path: '/w/web', capture: true, parent_id: null },
      ],
      '/api/cards': [
        card({ ...base, id: 10, key: 'NAC-10', title: 'Épico da api', type: 'epico', project_id: 1, children: { total: 2, done: 0 }, tree_totals: t(1) }),
        card({ ...base, id: 11, key: 'NAC-11', title: 'Filha do web', project_id: 2, parent_id: 10, parent_key: 'NAC-10', parent_title: 'Épico da api' }),
        card({ ...base, id: 12, key: 'NAC-12', title: 'Solta do web', project_id: 2 }),
      ],
    })
    wrap(<Board />, '/board?projeto=2')
    expect(await screen.findByText('Solta do web')).toBeInTheDocument()
    const sel = screen.getByLabelText('Filtrar por épico') as HTMLSelectElement
    expect(within(sel).getByRole('option', { name: 'NAC-10 Épico da api' })).toBeInTheDocument()
    fireEvent.change(sel, { target: { value: 'NAC-10' } })
    expect(await screen.findByText('Filha do web')).toBeInTheDocument()
    expect(screen.queryByText('Solta do web')).toBeNull()
  })
  it('?epico= fora das opções mostra uma opção com a chave', async () => {
    mock(tree)
    wrap(<Board />, '/board?epico=NAC-99')
    const sel = (await screen.findByLabelText('Filtrar por épico')) as HTMLSelectElement
    expect(sel.value).toBe('NAC-99')
    expect(within(sel).getByRole('option', { name: 'NAC-99' })).toBeInTheDocument()
  })
})

describe('Board enxuto (NAC-61)', () => {
  const ready = { met: 5, total: 5, ready: true }
  const long = 'Versão nova instalada e daemon reiniciado. '.repeat(8).trim()
  const done = (n: number) => card({ id: 20 + n, key: `NAC-${20 + n}`, title: `Feito ${n}`, column: 'concluido', updated_at: `2026-05-0${n}T00:00:00Z` })
  const lean = {
    '/api/projects': routes['/api/projects'],
    '/api/cards': [
      card({ id: 1, key: 'NAC-1', title: 'Card cru', column: 'backlog', type: 'bug', readiness: { met: 1, total: 5, ready: false } }),
      card({ id: 2, key: 'NAC-2', title: 'Rodando agora', column: 'em_andamento', live: true, agent: 'claude', session_count: 1, readiness: { met: 2, total: 5, ready: false } }),
      card({ id: 3, key: 'NAC-3', title: 'Pausado pronto', column: 'pausado', agent: 'claude', session_count: 2, readiness: ready, where_stopped: long }),
      card({ id: 4, key: 'NAC-4', title: 'Pausado parcial', column: 'pausado', agent: 'claude', session_count: 1, readiness: { met: 3, total: 5, ready: false } }),
      card({ id: 5, key: 'NAC-5', title: 'Em revisão velha', column: 'revisao', session_count: 1, readiness: ready, signal: 'aguardando_revisao', signal_since: ago(73) }),
      card({ id: 6, key: 'NAC-6', title: 'Em revisão nova', column: 'revisao', session_count: 1, readiness: ready }),
      ...[1, 2, 3, 4, 5].map(done),
    ],
  }
  const calls = (method: string) => (fetch as unknown as ReturnType<typeof vi.fn>).mock.calls
    .filter(([, i]) => (i?.method ?? 'GET') === method).map(([u, i]) => [u, i?.body ? JSON.parse(i.body) : undefined])

  it('"Onde parei" fica cortado em 2 linhas, com o texto completo na dica', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    const where = await screen.findByText(`Onde parei: ${long}`)
    expect(where).toHaveAttribute('title', long)
    expect(where.style.overflow).toBe('hidden')
    expect(where.style.webkitLineClamp ?? where.style.getPropertyValue('-webkit-line-clamp')).toBe('2')
  })

  it('não há seletor "Mover para…" no card; o botão ⋯ abre as ações e move', async () => {
    mock({ ...lean, '/api/cards/NAC-4': {} })
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-4/ })
    expect(screen.queryByRole('combobox', { name: /Mover NAC-/ })).toBeNull()
    expect(art).not.toHaveTextContent('Mover para')
    const btn = within(art).getByRole('button', { name: 'Ações de NAC-4' })
    expect(btn).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(btn)
    expect(btn).toHaveAttribute('aria-expanded', 'true')
    const group = within(art).getByRole('group', { name: 'Mover NAC-4 para' })
    expect(within(group).getAllByRole('button').map((b) => b.textContent)).toEqual(['Backlog', 'Em andamento', 'Revisão', 'Concluído'])
    fireEvent.click(within(group).getByRole('button', { name: 'Revisão' }))
    await waitFor(() => expect(calls('PATCH')).toEqual([['/api/cards/NAC-4', { column: 'revisao' }]]))
    expect(within(art).queryByRole('group', { name: 'Mover NAC-4 para' })).toBeNull()
  })

  it('Esc fecha as opções de mover', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-4/ })
    const btn = within(art).getByRole('button', { name: 'Ações de NAC-4' })
    fireEvent.click(btn)
    const opt = within(art).getByRole('button', { name: 'Backlog' })
    opt.focus()
    fireEvent.keyDown(opt, { key: 'Escape' })
    expect(within(art).queryByRole('group', { name: 'Mover NAC-4 para' })).toBeNull()
    expect(document.activeElement).toBe(btn)
  })

  it('ação principal: Continuar nos pausados (painel de continuar) e Revisar e aprovar na revisão', async () => {
    mock(lean)
    wrap(<Board />, '/board?projeto=1')
    await screen.findByText('Pausado pronto')
    expect(screen.getByRole('link', { name: 'Continuar NAC-3' })).toHaveAttribute('href', '/cards/NAC-3?projeto=1#cont-t')
    expect(screen.getByRole('link', { name: 'Continuar NAC-4' })).toHaveTextContent('Continuar')
    expect(screen.getByRole('link', { name: 'Revisar e aprovar NAC-5' })).toHaveAttribute('href', '/cards/NAC-5?projeto=1')
    expect(screen.getAllByRole('link', { name: /^Continuar / })).toHaveLength(2)
    expect(screen.getAllByRole('link', { name: /^Revisar e aprovar / })).toHaveLength(2)
  })

  it('faixa do topo mostra o que espera por você e leva à coluna', async () => {
    const scroll = vi.fn()
    Element.prototype.scrollIntoView = scroll
    mock(lean)
    wrap(<Board />, '/board')
    const strip = await screen.findByRole('group', { name: 'O que espera por você' })
    const names = within(strip).getAllByRole('button').map((b) => b.textContent)
    expect(names).toEqual(['2 aguardando sua revisão· a mais antiga há 3 dias', '1 pausado pronto para retomar', '1 agente ao vivo'])
    fireEvent.click(within(strip).getByRole('button', { name: /aguardando sua revisão/ }))
    expect(scroll).toHaveBeenCalledTimes(1)
    expect(scroll.mock.contexts[0]).toBe(screen.getByRole('region', { name: 'Revisão' }))
    expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Revisão' }))
    fireEvent.click(within(strip).getByRole('button', { name: /pronto para retomar/ }))
    expect(scroll.mock.contexts[1]).toBe(screen.getByRole('region', { name: 'Pausado / Handoff' }))
    fireEvent.click(within(strip).getByRole('button', { name: /ao vivo/ }))
    expect(scroll.mock.contexts[2]).toBe(screen.getByRole('region', { name: 'Em andamento' }))
  })

  it('faixa omite item zerado, a idade sem dado, e some sem itens', async () => {
    mock({ ...lean, '/api/cards': [lean['/api/cards'][0], lean['/api/cards'][5]] })
    const { unmount } = wrap(<Board />, '/board')
    const strip = await screen.findByRole('group', { name: 'O que espera por você' })
    expect(within(strip).getAllByRole('button').map((b) => b.textContent)).toEqual(['1 aguardando sua revisão'])
    unmount()
    mock({ ...lean, '/api/cards': [lean['/api/cards'][0]] })
    wrap(<Board />, '/board')
    await screen.findByText('Card cru')
    expect(screen.queryByRole('group', { name: 'O que espera por você' })).toBeNull()
  })

  it('backlog sem sessão: chave, tipo e título, sem sessões, custo nem handoff', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-1 / })
    expect(art).toHaveTextContent('NAC-1')
    expect(art).toHaveTextContent('▲ Bug')
    expect(art).toHaveTextContent('Card cru')
    expect(art).not.toHaveTextContent(/\d sess/)
    expect(art).not.toHaveTextContent('US$')
    expect(art).not.toHaveTextContent(/handoff|contexto/)
  })

  it('a chave do card nunca quebra de linha', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: /NAC-3/ })
    const key = within(art).getByTestId('card-key')
    expect(key).toHaveTextContent('NAC-3')
    expect(key.style.whiteSpace).toBe('nowrap')
  })

  it('indicador de handoff só quando informa algo', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    const text = async (k: string) => (await screen.findByRole('article', { name: new RegExp(`${k} `) }))
    expect(await text('NAC-3')).toHaveTextContent('pronto para retomar')
    expect(within(await text('NAC-3')).queryByRole('img')).toBeNull()
    expect(await text('NAC-4')).toHaveTextContent('contexto 3/5')
    expect(within(await text('NAC-4')).getByRole('img', { name: '3/5 para handoff' })).toBeInTheDocument()
    expect(await text('NAC-2')).toHaveTextContent('contexto 2/5')
    for (const k of ['NAC-1', 'NAC-5', 'NAC-6', 'NAC-25']) {
      expect(await text(k)).not.toHaveTextContent(/contexto|pronto para|handoff/)
      expect(within(await text(k)).queryByRole('img')).toBeNull()
    }
  })

  it('Concluído mostra os 3 mais recentes e expande no lugar', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    const col = await screen.findByRole('region', { name: 'Concluído' })
    await within(col).findByText('Feito 5')
    const titles = () => within(col).getAllByRole('article').map((a) => a.getAttribute('aria-label'))
    expect(titles()).toEqual(['NAC-25 Feito 5', 'NAC-24 Feito 4', 'NAC-23 Feito 3'])
    expect(within(col).getByText('5')).toBeInTheDocument() // o contador segue com o total
    const more = within(col).getByRole('button', { name: 'Ver os 5 concluídos' })
    expect(more).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(more)
    expect(titles()).toHaveLength(5)
    fireEvent.click(within(col).getByRole('button', { name: 'Mostrar só os 3 mais recentes' }))
    expect(titles()).toHaveLength(3)
  })

  it('com até 3 concluídos não há link para ver mais', async () => {
    mock({ ...lean, '/api/cards': [1, 2, 3].map(done) })
    wrap(<Board />, '/board')
    await screen.findByText('Feito 3')
    expect(screen.queryByRole('button', { name: /Ver os/ })).toBeNull()
  })

  it('a descrição da coluna vira dica do nome, fora do texto', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    await screen.findByText('Card cru')
    expect(screen.getByRole('heading', { name: 'Revisão' })).toHaveAttribute('title', 'O agente declarou pronto; aguarda você')
    expect(screen.getByRole('heading', { name: 'Backlog' })).toHaveAttribute('title', 'Criado por você ou por um agente, sem sessão ainda')
    expect(screen.queryByText('O agente declarou pronto; aguarda você')).toBeNull()
    expect(screen.queryByText('Aprovado por você')).toBeNull()
  })

  it('busca por chave e título, combinada com o filtro de tipo', async () => {
    mock(lean)
    wrap(<Board />, '/board')
    await screen.findByText('Card cru')
    const box = screen.getByRole('searchbox', { name: 'Buscar card' })
    fireEvent.change(box, { target: { value: 'revisao' } })
    expect(screen.getAllByRole('article').map((a) => a.getAttribute('aria-label'))).toEqual(['NAC-5 Em revisão velha', 'NAC-6 Em revisão nova'])
    fireEvent.change(box, { target: { value: 'nac-2' } })
    expect(screen.getAllByRole('article')).toHaveLength(4) // NAC-2 e NAC-21..25 cortados em 3
    fireEvent.change(box, { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Filtrar por tipo de card' }))
    fireEvent.click(screen.getByRole('option', { name: /Bug/ }))
    expect(screen.getAllByRole('article').map((a) => a.getAttribute('aria-label'))).toEqual(['NAC-1 Card cru'])
    fireEvent.change(box, { target: { value: 'pausado' } })
    expect(screen.queryAllByRole('article')).toHaveLength(0)
  })
})

describe('Board estilo Jira (drawer, raias e criação inline)', () => {
  it('clicar no card abre o drawer lateral e permite editar prioridade', async () => {
    const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if (url === '/api/projects') return new Response(JSON.stringify(routes['/api/projects']), { status: 200 })
      if (url === '/api/cards') return new Response(JSON.stringify([card({ id: 1, key: 'NAC-1', title: 'Ajustar drawer', priority: 'media', where_stopped: 'Falta CSS' })]), { status: 200 })
      if (url === '/api/cards/NAC-1' && (!init?.method || init.method === 'GET')) {
        return new Response(JSON.stringify({
          ...card({ id: 1, key: 'NAC-1', title: 'Ajustar drawer', priority: 'media', goal: 'Abrir sem sair do board', where_stopped: 'Falta CSS' }),
          content: { decisions: [], files: [], todos: [{ id: 1, card_id: 1, text: 'Testar Esc', done: false, session_id: '' }], questions: [], plan: null },
          totals: { cost_usd: 1.25, unpriced: false, credits: 0 },
          readiness: { met: 3, total: 5, ready: false, items: [] },
        }), { status: 200 })
      }
      if (url === '/api/cards/NAC-1' && init?.method === 'PATCH') return new Response('{}', { status: 200 })
      return new Response('{}', { status: 404 })
    })
    vi.stubGlobal('fetch', fn)
    wrap(<Board />, '/board')
    const art = await screen.findByRole('article', { name: 'NAC-1 Ajustar drawer' })
    fireEvent.click(art)
    const drawer = await screen.findByRole('complementary', { name: 'Detalhes do card NAC-1' })
    await waitFor(() => expect(within(drawer).getByLabelText('Objetivo do card')).toHaveValue('Abrir sem sair do board'))
    expect(within(drawer).getByText('○ Testar Esc')).toBeInTheDocument()
    fireEvent.change(within(drawer).getByLabelText('Prioridade do card'), { target: { value: 'alta' } })
    await waitFor(() => expect(fn.mock.calls.some(([u, i]) => u === '/api/cards/NAC-1' && i?.method === 'PATCH' && i.body === JSON.stringify({ priority: 'alta' }))).toBe(true))
    fireEvent.click(within(drawer).getByRole('button', { name: 'Fechar' }))
    expect(screen.queryByRole('complementary', { name: 'Detalhes do card NAC-1' })).toBeNull()
  })

  it('agrupar por prioridade cria raias recolhíveis', async () => {
    mock({
      '/api/projects': routes['/api/projects'],
      '/api/cards': [
        card({ id: 1, key: 'NAC-1', title: 'Crítico', priority: 'mais_alta' }),
        card({ id: 2, key: 'NAC-2', title: 'Normal', priority: 'media' }),
      ],
    })
    wrap(<Board />, '/board')
    await screen.findByText('Crítico')
    fireEvent.change(screen.getByLabelText('Agrupar por raia'), { target: { value: 'priority' } })
    const laneBtn = await screen.findByRole('button', { name: /^Mais alta/ })
    expect(laneBtn).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(laneBtn)
    expect(laneBtn).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('Crítico')).toBeNull()
    expect(screen.getByText('Normal')).toBeInTheDocument()
  })

  it('botão + Criar no Backlog cria card inline', async () => {
    const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if (url === '/api/projects') return new Response(JSON.stringify([{ id: 1, name: 'api', path: '/w/api', capture: true, kind: 'repo' }]), { status: 200 })
      if (url === '/api/cards' && init?.method === 'POST') return new Response(JSON.stringify({ key: 'NAC-99' }), { status: 200 })
      if (url === '/api/cards') return new Response(JSON.stringify([]), { status: 200 })
      return new Response('{}', { status: 404 })
    })
    vi.stubGlobal('fetch', fn)
    wrap(<Board />, '/board')
    const backlog = await screen.findByRole('region', { name: 'Backlog' })
    fireEvent.click(await within(backlog).findByRole('button', { name: '+ Criar' }))
    fireEvent.change(within(backlog).getByLabelText('Título do novo card'), { target: { value: 'Novo card inline' } })
    fireEvent.change(within(backlog).getByLabelText('Tipo do novo card'), { target: { value: 'bug' } })
    fireEvent.click(within(backlog).getByRole('button', { name: 'Criar' }))
    await waitFor(() => expect(fn.mock.calls.some(([u, i]) => u === '/api/cards' && i?.method === 'POST' && i.body === JSON.stringify({ title: 'Novo card inline', type: 'bug', project_id: 1 }))).toBe(true))
  })

  it('filtra por pessoa e prazo usando listboxes', async () => {
    mock({
      '/api/projects': routes['/api/projects'],
      '/api/cards': [
        card({ id: 1, key: 'NAC-1', title: 'Card Breno atrasado', assignee: 'Breno', due_at: '2020-01-01', column: 'backlog' }),
        card({ id: 2, key: 'NAC-2', title: 'Card Ana sem prazo', assignee: 'Ana', due_at: '', column: 'backlog' }),
      ],
    })
    wrap(<Board />, '/board')
    expect(await screen.findByText('Card Breno atrasado')).toBeInTheDocument()
    expect(screen.getByText('Card Ana sem prazo')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Filtrar por pessoa' }))
    fireEvent.click(screen.getByRole('option', { name: 'Breno' }))
    expect(screen.getByText('Card Breno atrasado')).toBeInTheDocument()
    expect(screen.queryByText('Card Ana sem prazo')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Limpar filtros' }))
    expect(screen.getByText('Card Ana sem prazo')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Filtrar por prazo' }))
    fireEvent.click(screen.getByRole('option', { name: 'Atrasados' }))
    expect(screen.getByText('Card Breno atrasado')).toBeInTheDocument()
    expect(screen.queryByText('Card Ana sem prazo')).toBeNull()
  })
})

describe('Board criar nas raias (NAC-168)', () => {
  const data = [
    card({ id: 1, key: 'NAC-1', title: 'Plataforma', type: 'epico', project_id: 2, priority: 'media' }),
    card({ id: 2, key: 'NAC-2', title: 'Filha', project_id: 2, parent_key: 'NAC-1', parent_title: 'Plataforma', priority: 'media' }),
    card({ id: 3, key: 'NAC-3', title: 'Solta', project_id: 1, priority: 'alta' }),
  ]
  function stub() {
    const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if (init?.method === 'POST') return new Response('{}', { status: 201 })
      const r = url === '/api/projects' ? routes['/api/projects'] : url === '/api/cards' ? data : undefined
      return r === undefined ? new Response('{}', { status: 404 }) : new Response(JSON.stringify(r), { status: 200 })
    })
    vi.stubGlobal('fetch', fn)
    return fn
  }
  async function group(mode: string) {
    await screen.findByText('Solta')
    fireEvent.change(screen.getByLabelText('Agrupar por raia'), { target: { value: mode } })
  }
  async function create(fn: ReturnType<typeof stub>, button: string) {
    fireEvent.click(screen.getByRole('button', { name: button }))
    fireEvent.change(screen.getByLabelText('Título do novo card'), { target: { value: 'Algo' } })
    fireEvent.click(screen.getByRole('button', { name: 'Criar' }))
    const posts = () => fn.mock.calls.filter(([, i]) => i?.method === 'POST')
    await waitFor(() => expect(posts()).toHaveLength(1))
    return JSON.parse(posts()[0][1]!.body!)
  }

  it('filtrado por épico, o + Criar vem com ele escolhido', async () => {
    const fn = stub()
    wrap(<Board />, '/board?epico=NAC-1')
    await screen.findByText('Filha')
    fireEvent.click(await screen.findByRole('button', { name: '+ Criar' }))
    expect((screen.getByLabelText('Épico do novo card') as HTMLSelectElement).value).toBe('NAC-1')
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(await create(fn, '+ Criar')).toMatchObject({ parent_key: 'NAC-1', project_id: 2 })
  })

  it('agrupado por épico: cada raia tem o seu, com o épico dela', async () => {
    const fn = stub()
    wrap(<Board />, '/board')
    await group('epic')
    expect(screen.getByRole('button', { name: '+ Criar em Sem épico' })).toBeInTheDocument()
    expect(await create(fn, '+ Criar em NAC-1 · Plataforma')).toMatchObject({ parent_key: 'NAC-1', project_id: 2 })
  })

  it('na raia Sem épico, o épico vem vazio', async () => {
    const fn = stub()
    wrap(<Board />, '/board')
    await group('epic')
    expect(await create(fn, '+ Criar em Sem épico')).not.toHaveProperty('parent_key')
  })

  it('raia de prioridade envia priority', async () => {
    const fn = stub()
    wrap(<Board />, '/board')
    await group('priority')
    expect(await create(fn, '+ Criar em Alta')).toMatchObject({ priority: 'alta' })
  })

  it('raia de projeto envia project_id', async () => {
    const fn = stub()
    wrap(<Board />, '/board')
    await group('project')
    expect(await create(fn, '+ Criar em web')).toMatchObject({ project_id: 2 })
  })
})

describe('Board menu ⋯ (NAC-168)', () => {
  const epic = card({ id: 7, key: 'NAC-7', title: 'Plataforma', type: 'epico', children: { total: 3, done: 1 } })
  const data = { '/api/projects': routes['/api/projects'], '/api/cards': [card({ id: 1, key: 'NAC-1', title: 'Solto' }), epic] }
  function stub(refusal?: string) {
    const fn = vi.fn(async (url: string, init?: { method?: string }) => {
      if (init?.method === 'DELETE' && refusal) return new Response(JSON.stringify({ error: refusal }), { status: 409 })
      if (init?.method !== 'GET') return new Response('{}', { status: 200 })
      const r = (data as Record<string, unknown>)[url]
      return r === undefined ? new Response('{}', { status: 404 }) : new Response(JSON.stringify(r), { status: 200 })
    })
    vi.stubGlobal('fetch', fn)
    return fn
  }
  const posts = (fn: ReturnType<typeof stub>) => fn.mock.calls.filter(([, i]) => i?.method !== 'GET').map(([u, i]) => `${i?.method} ${u}`)
  async function openMenu(key: string) {
    const art = await screen.findByRole('article', { name: new RegExp(`${key} `) })
    const btn = within(art).getByRole('button', { name: `Ações de ${key}` })
    fireEvent.click(btn)
    return { art, btn, menu: within(art).getByRole('group', { name: `Ações de ${key}` }) }
  }

  it('tem Editar, Mover para, Arquivar e Excluir', async () => {
    stub()
    wrap(<Board />, '/board')
    const { menu } = await openMenu('NAC-1')
    expect(within(menu).getByRole('button', { name: 'Editar' })).toBeInTheDocument()
    expect(within(menu).getByText('Mover para')).toBeInTheDocument()
    expect(within(menu).getByRole('button', { name: 'Arquivar' })).toBeInTheDocument()
    expect(within(menu).getByRole('button', { name: 'Excluir' })).toBeInTheDocument()
  })

  it('Editar abre o painel do card', async () => {
    stub()
    wrap(<Board />, '/board')
    const { menu } = await openMenu('NAC-1')
    fireEvent.click(within(menu).getByRole('button', { name: 'Editar' }))
    expect(screen.getByRole('complementary', { name: 'Detalhes do card NAC-1' })).toBeInTheDocument()
  })

  it('arquivar épico avisa das filhas e só chama o servidor após confirmar', async () => {
    const fn = stub()
    wrap(<Board />, '/board')
    const { menu, btn } = await openMenu('NAC-7')
    fireEvent.click(within(menu).getByRole('button', { name: 'Arquivar' }))
    const dialog = screen.getByRole('dialog', { name: 'Arquivar NAC-7' })
    expect(dialog).toHaveTextContent('As 3 filhas vão junto.')
    expect(posts(fn)).toEqual([])
    // Clicar no diálogo não abre o painel do card.
    fireEvent.click(within(dialog).getByText('As 3 filhas vão junto.'))
    expect(screen.queryByRole('complementary')).toBeNull()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Arquivar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(posts(fn)).toEqual(['POST /api/cards/NAC-7/archive'])
    expect(btn).toHaveAttribute('aria-expanded', 'false')
  })

  it('exclusão recusada mostra a mensagem e Arquivar em vez disso', async () => {
    const msg = 'NAC-1 tem histórico de agente e não pode ser excluído. Arquive-o: o histórico e o custo ficam.'
    stub(msg)
    wrap(<Board />, '/board')
    const { menu, btn } = await openMenu('NAC-1')
    fireEvent.click(within(menu).getByRole('button', { name: 'Excluir' }))
    const dialog = screen.getByRole('dialog', { name: 'Excluir NAC-1' })
    expect(dialog).toHaveTextContent('NAC-1 · Solto')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Excluir de vez' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(msg)
    expect(within(dialog).getByRole('button', { name: 'Arquivar em vez disso' })).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(btn).toHaveFocus()
  })
})

describe('Board editar no painel (NAC-168)', () => {
  type Row = ReturnType<typeof card> & Record<string, unknown>
  function server() {
    const db: Row[] = [
      card({ id: 1, key: 'NAC-1', title: 'Solto', goal: 'meta', done_when: 'critério', assignee: 'ana' }) as Row,
      card({ id: 2, key: 'NAC-2', title: 'Outro', goal: 'outra meta' }) as Row,
      card({ id: 7, key: 'NAC-7', title: 'Plataforma', type: 'epico' }) as Row,
      card({ id: 8, key: 'NAC-8', title: 'Antigo', type: 'epico', column: 'concluido' }) as Row,
    ]
    const sent: { url: string; body: Record<string, unknown>; open: boolean }[] = []
    const state = { refusal: '', hold: null as Promise<void> | null }
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      const ok = (v: unknown) => new Response(JSON.stringify(v), { status: 200 })
      const key = url.replace('/api/cards/', '')
      if (init?.method === 'PATCH') {
        const body = JSON.parse(init.body!) as Record<string, unknown>
        sent.push({ url, body, open: !!document.querySelector('.board-drawer') })
        if (state.hold) await state.hold
        if (state.refusal) return new Response(JSON.stringify({ error: state.refusal }), { status: 409 })
        Object.assign(db.find((c) => c.key === key)!, body)
        return ok({})
      }
      if (url === '/api/projects') return ok(routes['/api/projects'])
      if (url === '/api/cards') return ok(db)
      const found = db.find((c) => c.key === key)
      if (found) return ok({ ...found, content: { decisions: [], files: [], todos: [], questions: [], plan: null }, readiness: { met: 0, total: 5, ready: false, items: [] } })
      return new Response('{}', { status: 404 })
    }))
    return { db, sent, state, bodies: () => sent.map((s) => s.body) }
  }
  function Where() {
    return <output data-testid="where">{useLocation().pathname}</output>
  }
  function mount() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/board']}><Board /><Where /></MemoryRouter></QueryClientProvider>)
    return qc
  }
  async function open(key = 'NAC-1') {
    fireEvent.click(await screen.findByRole('article', { name: new RegExp(`${key} `) }))
    return screen.getByRole('complementary', { name: `Detalhes do card ${key}` })
  }
  const drawerGone = () => expect(screen.queryByRole('complementary')).toBeNull()
  const field = (d: HTMLElement, label: string) => within(d).getByLabelText(label)
  const type = (d: HTMLElement, label: string, value: string) => fireEvent.change(field(d, label), { target: { value } })
  // Dá tempo a um PATCH que não deveria sair.
  const settle = () => act(() => new Promise((r) => setTimeout(r, 20)))

  it.each([
    ['Título do card', 'Novo título', { title: 'Novo título' }],
    ['Objetivo do card', 'Nova meta', { goal: 'Nova meta' }],
    ['Pronto quando', 'Testes verdes', { done_when: 'Testes verdes' }],
  ])('%s grava ao sair do campo', async (label, value, body) => {
    const s = server()
    mount()
    const d = await open()
    type(d, label, value)
    expect(s.sent).toEqual([])
    fireEvent.blur(field(d, label))
    await waitFor(() => expect(s.bodies()).toEqual([body]))
    expect(s.sent[0].url).toBe('/api/cards/NAC-1')
  })

  it('Épico do card grava e "sem épico" envia parent_key vazio', async () => {
    const s = server()
    mount()
    const d = await open()
    const select = field(d, 'Épico do card')
    expect(within(select).queryByRole('option', { name: /Antigo/ })).toBeNull()
    fireEvent.change(select, { target: { value: 'NAC-7' } })
    await waitFor(() => expect(s.bodies()).toEqual([{ parent_key: 'NAC-7' }]))
    await waitFor(() => expect(select).toHaveValue('NAC-7'))
    await waitFor(() => expect(select).toBeEnabled())
    fireEvent.change(select, { target: { value: '' } })
    await waitFor(() => expect(s.bodies()).toEqual([{ parent_key: 'NAC-7' }, { parent_key: '' }]))
  })

  it('o épico atual aparece no seletor mesmo concluído', async () => {
    const s = server()
    Object.assign(s.db[0], { parent_key: 'NAC-8', parent_title: 'Antigo' })
    mount()
    const d = await open()
    expect(field(d, 'Épico do card')).toHaveValue('NAC-8')
  })

  it('num épico o seletor de épico não aparece', async () => {
    server()
    mount()
    const d = await open('NAC-7')
    expect(within(d).queryByLabelText('Épico do card')).toBeNull()
  })

  it('título vazio não grava e volta ao anterior', async () => {
    const s = server()
    mount()
    const d = await open()
    type(d, 'Título do card', '   ')
    fireEvent.blur(field(d, 'Título do card'))
    expect(field(d, 'Título do card')).toHaveValue('Solto')
    type(d, 'Título do card', '')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(drawerGone)
    await settle()
    expect(s.sent).toEqual([])
  })

  const exits: [string, (d: HTMLElement) => void][] = [
    ['Esc', () => fireEvent.keyDown(document, { key: 'Escape' })],
    ['clique fora', () => fireEvent.mouseDown(document.querySelector('.board-drawer-backdrop')!)],
    ['Fechar', (d) => fireEvent.click(within(d).getByRole('button', { name: 'Fechar' }))],
  ]
  it.each(exits)('%s grava o que foi digitado antes de fechar', async (_, leave) => {
    const s = server()
    mount()
    const d = await open()
    type(d, 'Objetivo do card', 'digitado agora')
    type(d, 'Pessoa responsável', 'bia')
    leave(d)
    await waitFor(drawerGone)
    expect(s.bodies()).toEqual([{ goal: 'digitado agora' }, { assignee: 'bia' }])
    expect(s.sent.every((p) => p.open)).toBe(true)
  })

  it('sair do campo e fechar em seguida envia uma vez só', async () => {
    const s = server()
    let release = () => {}
    s.state.hold = new Promise<void>((r) => { release = r })
    mount()
    const d = await open()
    type(d, 'Objetivo do card', 'uma vez')
    fireEvent.blur(field(d, 'Objetivo do card'))
    fireEvent.click(within(d).getByRole('button', { name: 'Fechar' }))
    expect(screen.getByRole('complementary')).toBeInTheDocument()
    await act(async () => release())
    await waitFor(drawerGone)
    expect(s.bodies()).toEqual([{ goal: 'uma vez' }])
  })

  it.each(exits)('gravação recusada: %s mantém o painel, o texto e o motivo', async (_, leave) => {
    const s = server()
    s.state.refusal = 'recusado pelo servidor'
    mount()
    const d = await open()
    type(d, 'Objetivo do card', 'não pode sumir')
    leave(d)
    expect(await within(d).findByRole('alert')).toHaveTextContent('Objetivo não foi salvo: recusado pelo servidor')
    expect(field(d, 'Objetivo do card')).toHaveValue('não pode sumir')
    // Só um gesto explícito descarta, e sem tentar gravar de novo.
    const before = s.sent.length
    fireEvent.click(within(d).getByRole('button', { name: 'Fechar sem salvar' }))
    drawerGone()
    await settle()
    expect(s.sent).toHaveLength(before)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it.each(['Abrir página ↗', 'Abrir card completo'])('o link "%s" grava antes de navegar', async (name) => {
    const s = server()
    mount()
    const d = await open()
    type(d, 'Objetivo do card', 'antes de sair')
    fireEvent.click(within(d).getByRole('link', { name }))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/cards/NAC-1'))
    expect(s.bodies()).toEqual([{ goal: 'antes de sair' }])
  })

  it('link com gravação recusada não navega', async () => {
    const s = server()
    s.state.refusal = 'recusado pelo servidor'
    mount()
    const d = await open()
    type(d, 'Objetivo do card', 'fico aqui')
    fireEvent.click(within(d).getByRole('link', { name: 'Abrir card completo' }))
    expect(await within(d).findByRole('alert')).toHaveTextContent('recusado pelo servidor')
    expect(screen.getByTestId('where')).toHaveTextContent('/board')
    expect(field(d, 'Objetivo do card')).toHaveValue('fico aqui')
  })

  async function editOther() {
    const art = screen.getByRole('article', { name: /NAC-2 / })
    fireEvent.click(within(art).getByRole('button', { name: 'Ações de NAC-2' }))
    fireEvent.click(within(art).getByRole('button', { name: 'Editar' }))
    return screen.getByRole('complementary', { name: 'Detalhes do card NAC-2' })
  }

  it('trocar de card grava no card certo', async () => {
    const s = server()
    mount()
    const d = await open()
    type(d, 'Objetivo do card', 'é do NAC-1')
    const other = await editOther()
    expect(field(other, 'Objetivo do card')).toHaveValue('outra meta')
    await waitFor(() => expect(s.sent.map((p) => [p.url, p.body])).toEqual([['/api/cards/NAC-1', { goal: 'é do NAC-1' }]]))
  })

  it('card que some do board: recusa vira aviso no Board com o texto', async () => {
    const s = server()
    const qc = mount()
    const d = await open()
    type(d, 'Objetivo do card', 'texto para copiar')
    s.state.refusal = 'NAC-1 está arquivado'
    s.db.splice(0, 1)
    await act(() => qc.invalidateQueries({ queryKey: ['cards'] }))
    await waitFor(drawerGone)
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('NAC-1: Objetivo não foi salvo: NAC-1 está arquivado')
    expect(alert).toHaveTextContent('texto para copiar')
    fireEvent.click(within(alert).getByRole('button', { name: 'Dispensar' }))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('fechar a aba com texto não gravado pede confirmação', async () => {
    server()
    mount()
    const d = await open()
    // returnValue próprio no evento: navegadores antigos pedem '' além do preventDefault.
    const unload = () => {
      const e = new Event('beforeunload', { cancelable: true })
      Object.defineProperty(e, 'returnValue', { value: 'intocado', writable: true })
      window.dispatchEvent(e)
      return [e.defaultPrevented, e.returnValue as unknown]
    }
    expect(unload()).toEqual([false, 'intocado'])
    type(d, 'Objetivo do card', 'ainda não gravado')
    expect(unload()).toEqual([true, ''])
  })

  it('o eco de uma gravação anterior não apaga o texto mais novo, ainda a caminho', async () => {
    const s = server()
    const holds: (() => void)[] = []
    const hold = () => { s.state.hold = new Promise<void>((r) => { holds.push(r) }) }
    hold()
    mount()
    const d = await open()
    await waitFor(() => expect(within(d).queryByText('Carregando detalhes…')).toBeNull())
    type(d, 'Objetivo do card', 'X')
    fireEvent.blur(field(d, 'Objetivo do card'))
    await waitFor(() => expect(s.sent).toHaveLength(1))
    type(d, 'Objetivo do card', 'XY')
    fireEvent.keyDown(document, { key: 'Escape' })
    hold() // o segundo PATCH fica preso
    s.db[0].done_when = 'chegou o eco'
    await act(async () => holds[0]())
    await waitFor(() => expect(field(d, 'Pronto quando')).toHaveValue('chegou o eco'))
    expect(field(d, 'Objetivo do card')).toHaveValue('XY')
    await act(async () => holds[1]())
    await waitFor(drawerGone)
    expect(s.bodies()).toEqual([{ goal: 'X' }, { goal: 'XY' }])
  })

  it('atualização do servidor não apaga o que está sendo digitado', async () => {
    const s = server()
    const qc = mount()
    const d = await open()
    await waitFor(() => expect(within(d).queryByText('Carregando detalhes…')).toBeNull())
    type(d, 'Objetivo do card', 'estou digitando')
    Object.assign(s.db[0], { goal: 'meta do agente', done_when: 'critério novo' })
    await act(() => qc.invalidateQueries({ queryKey: ['card', 'NAC-1'] }))
    await waitFor(() => expect(field(d, 'Pronto quando')).toHaveValue('critério novo'))
    expect(field(d, 'Objetivo do card')).toHaveValue('estou digitando')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(drawerGone)
    expect(s.bodies()).toEqual([{ goal: 'estou digitando' }])
  })
})

describe('Board aviso de erro (NAC-168)', () => {
  const msg = 'a coluna do épico segue as filhas'
  function stub() {
    const state = { refuse: true }
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string }) => {
      if (init?.method === 'PATCH') {
        return state.refuse ? new Response(JSON.stringify({ error: msg }), { status: 409 }) : new Response('{}', { status: 200 })
      }
      const r = (routes as Record<string, unknown>)[url]
      return r === undefined ? new Response('{}', { status: 404 }) : new Response(JSON.stringify(r), { status: 200 })
    }))
    return state
  }
  async function move() {
    const art = await screen.findByRole('article', { name: /NAC-3 / })
    fireEvent.click(within(art).getByRole('button', { name: 'Ações de NAC-3' }))
    fireEvent.click(within(art).getByRole('button', { name: 'Concluído' }))
  }

  it('some sozinho depois de 8 s', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    stub()
    wrap(<Board />, '/board')
    await move()
    expect(await screen.findByRole('alert')).toHaveTextContent(msg)
    await act(() => vi.advanceTimersByTimeAsync(7000))
    expect(screen.getByRole('alert')).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(1100))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('some no próximo movimento aceito', async () => {
    const state = stub()
    wrap(<Board />, '/board')
    await move()
    expect(await screen.findByRole('alert')).toHaveTextContent(msg)
    state.refuse = false
    await move()
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })
})
