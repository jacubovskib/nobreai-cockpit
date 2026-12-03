import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Sprint } from './Sprint'
import { CAN_MEMBRO, ana, beto, mockFetch, sprintBoardFixture, wrap } from '../testutil'
import type { SprintBoard, SprintBoardItem } from '../types'

afterEach(() => vi.unstubAllGlobals())

const settings = { name: 'Nobre Dev', key_prefix: 'PRD', timezone: 'America/Sao_Paulo', po_member_id: 1 }
const base = sprintBoardFixture

function routes(board: SprintBoard | null = base, extra: Record<string, unknown> = {}) {
  return {
    'GET /api/me': beto,
    'GET /api/members': [ana, beto],
    'GET /api/settings': settings,
    'GET /api/sprint': board ? board : () => ({ status: 204 }),
    ...extra,
  }
}

const coluna = (nome: string) => screen.getByRole('region', { name: nome })
const cartao = (key: string) => screen.getByRole('link', { name: new RegExp(`\\b${key}\\b`) })

describe('Sprint ativo', () => {
  it('mostra resumo, colunas e dicas', async () => {
    mockFetch(routes())
    wrap(<Sprint />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })).toBeInTheDocument()
    expect(screen.getByText('Produto / Sprint ativo')).toBeInTheDocument()
    expect(screen.getByText('19 nov – 28 nov · faltam 6 dias úteis')).toBeInTheDocument()

    const resumo = screen.getByRole('region', { name: 'Resumo do sprint' })
    expect(resumo).toHaveTextContent('Login funcionando')
    expect(resumo).toHaveTextContent('3 de 8 · 5 em revisão')
    expect(resumo).toHaveTextContent('1 sem estimativa')
    expect(resumo).toHaveTextContent('US$ 6,50 de 300')
    expect(resumo).toHaveTextContent('parcial')
    expect(resumo).toHaveTextContent('1 sessão sem custo compartilhado')
    expect(resumo).toHaveTextContent('1 pergunta do agente esperando produto')
    expect(resumo).toHaveTextContent('1 card sem notícia há 3 h')
    expect(resumo).not.toHaveTextContent('nada esperando produto')

    expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label')).filter((n) => n !== 'Resumo do sprint'))
      .toEqual(['A fazer', 'Em andamento', 'Revisão', 'Concluído'])
    expect(coluna('A fazer')).toHaveTextContent('1 · 0 pts')
    expect(coluna('A fazer')).toHaveTextContent('Atribuída; o dev ainda não clicou em Projetar')
    expect(coluna('Em andamento')).toHaveTextContent('0 · 0 pts')
    expect(coluna('Em andamento')).toHaveTextContent('Uma sessão de agente trabalha no card ligado')
    expect(coluna('Revisão')).toHaveTextContent('1 · 5 pts')
    expect(coluna('Revisão')).toHaveTextContent('O agente declarou pronto; falta aceite')
    expect(coluna('Concluído')).toHaveTextContent('1 · 3 pts')
    expect(coluna('Concluído')).toHaveTextContent('Aceito por produto')

    const p1 = cartao('PRD-1')
    expect(p1).toHaveAttribute('href', '/historia/PRD-1')
    expect(p1).toHaveTextContent('História')
    expect(p1).toHaveTextContent('3 pts')
    expect(p1).toHaveTextContent('Acesso')
    expect(p1).toHaveTextContent('Beto')
    expect(p1).toHaveTextContent('Claude Code')
    expect(await within(p1).findByText('aceito por Ana em 21 nov')).toBeInTheDocument()
    // O nome do link lê o cartão inteiro: sinal e aviso chegam ao leitor de tela.
    expect(p1).toHaveAccessibleName(/aceito por Ana em 21 nov/)
    expect(screen.getByRole('link', { name: /Agente perguntou: falta resposta de produto/ })).toBeInTheDocument()
    expect(within(coluna('Revisão')).getByText('Agente perguntou: falta resposta de produto')).toBeInTheDocument()
    const p3 = cartao('PRD-3')
    expect(p3).toHaveTextContent('?')
    expect(p3).toHaveTextContent('sem responsável')
    expect(p3).toHaveTextContent('aberto por Ana pela web')
  })

  it('linha de datas, Scrum Master, custo acima do orçamento e nada esperando produto', async () => {
    const board: SprintBoard = {
      ...base, days: 0, days_kind: 'ultimo_dia', sprint: { ...base.sprint, scrum_master_id: 1 },
      summary: { ...base.summary, cost: { cost_usd: 342.4, cost_restricted: false }, unshared_sessions: 0, unestimated: 0 },
      attention: { product_questions: 0, stale_cards: 0, stale_max_s: null },
    }
    mockFetch(routes(board))
    wrap(<Sprint />)
    expect(await screen.findByText('19 nov – 28 nov · último dia · Scrum Master: Ana')).toBeInTheDocument()
    const resumo = screen.getByRole('region', { name: 'Resumo do sprint' })
    expect(resumo).toHaveTextContent('US$ 342 de 300')
    expect(resumo).toHaveTextContent('acima do orçamento')
    expect(resumo).toHaveTextContent('nada esperando produto')
    expect(resumo).not.toHaveTextContent('sem estimativa')
    expect(screen.getByTestId('barra-custo').getAttribute('style')).toContain('var(--warn)')
  })

  it('passou do fim, com e sem dias úteis, e sem notícia sem hora', async () => {
    const board: SprintBoard = { ...base, days: 2, days_kind: 'passou', attention: { product_questions: 0, stale_cards: 2, stale_max_s: null } }
    mockFetch(routes(board))
    const { unmount } = wrap(<Sprint />)
    expect(await screen.findByText('19 nov – 28 nov · passou do fim há 2 dias úteis')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Resumo do sprint' })).toHaveTextContent(/2 cards sem notícia$/)
    unmount()
    mockFetch(routes({ ...board, days: 0 }))
    wrap(<Sprint />)
    expect(await screen.findByText('19 nov – 28 nov · passou do fim')).toBeInTheDocument()
  })

  it('filtro por responsável e por pergunta se somam', async () => {
    const extra: SprintBoardItem = {
      ...base.items[2], key: 'PRD-4', title: 'Painel', state: 'em_andamento', assignee_id: 1, points: 2, product_questions: 1,
      signal: { kind: 'atribuida', dot: 'cinza', member_id: 1 },
    }
    mockFetch(routes({ ...base, items: [...base.items, extra] }))
    wrap(<Sprint />)
    const barra = await screen.findByRole('toolbar', { name: 'Filtros' })
    expect(within(barra).getAllByRole('button').map((b) => b.textContent)).toEqual(['Todos', 'Ana', 'Beto', 'Só com pergunta para produto'])

    await userEvent.click(within(barra).getByRole('button', { name: 'Beto' }))
    expect(within(barra).getByRole('button', { name: 'Beto' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByRole('link', { name: /^PRD-3\b/ })).toBeNull()
    expect(screen.queryByRole('link', { name: /^PRD-4\b/ })).toBeNull()
    expect(coluna('A fazer')).toHaveTextContent('0 · 0 pts')
    expect(coluna('A fazer')).toHaveTextContent('Nenhuma história com esse filtro.')

    await userEvent.click(within(barra).getByRole('button', { name: 'Só com pergunta para produto' }))
    expect(cartao('PRD-2')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /^PRD-1\b/ })).toBeNull()
    expect(coluna('Concluído')).toHaveTextContent('Nenhuma história com esse filtro.')

    await userEvent.click(within(barra).getByRole('button', { name: 'Todos' }))
    expect(cartao('PRD-2')).toBeInTheDocument()
    expect(cartao('PRD-4')).toBeInTheDocument()
    expect(coluna('Em andamento')).toHaveTextContent('1 · 2 pts')
    expect(screen.queryByRole('link', { name: /^PRD-1\b/ })).toBeNull()
  })

  it('custo restrito não mostra valor no cartão', async () => {
    const items = base.items.map((i) => (i.key === 'PRD-1' ? { ...i, cost: { cost_usd: 142.4, cost_restricted: false } } : i))
    mockFetch(routes({ ...base, items }))
    wrap(<Sprint />)
    await screen.findByRole('heading', { level: 1 })
    expect(cartao('PRD-2')).not.toHaveTextContent(/US\$/)
    expect(cartao('PRD-1')).toHaveTextContent('US$ 142')
    expect(cartao('PRD-1')).not.toHaveTextContent('US$ 142,40')
  })

  it('esconde Encerrar sem encerrar_sprint em can', async () => {
    const sem = { ...beto, can: CAN_MEMBRO.filter((a) => a !== 'encerrar_sprint' && a !== 'editar_backlog') }
    mockFetch(routes(base, { 'GET /api/me': sem }))
    const { unmount } = wrap(<Sprint />)
    await screen.findByRole('heading', { level: 1 })
    expect(screen.queryByRole('button', { name: 'Encerrar sprint' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'Nova história' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'Colar markdown' })).toBeNull()
    unmount()

    mockFetch(routes())
    wrap(<Sprint />)
    expect(await screen.findByRole('button', { name: 'Encerrar sprint' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Nova história' })).toHaveAttribute('href', '/novo')
    expect(screen.getByRole('link', { name: 'Colar markdown' })).toBeInTheDocument()
  })

  it('encerrar manda next e backlog escolhidos', async () => {
    let sprintCalls = 0
    let body: unknown = null
    mockFetch(routes(base, {
      'GET /api/sprint': () => (++sprintCalls === 1 ? { body: base } : { status: 204, headers: { 'X-Sprint-Planejado': '2' } }),
      'POST /api/sprints/1/close': (init: RequestInit | undefined) => {
        body = JSON.parse(String(init?.body))
        return { body: { closed: base.sprint, next: { ...base.sprint, id: 2, number: 2, state: 'planejado' } } }
      },
    }))
    const { qc } = wrap(<Sprint />)
    const inval = vi.spyOn(qc, 'invalidateQueries')
    await userEvent.click(await screen.findByRole('button', { name: 'Encerrar sprint' }))
    const dlg = screen.getByRole('dialog', { name: 'Encerrar Sprint 1' })
    expect(within(dlg).queryByLabelText('Destino de PRD-1')).toBeNull()
    expect(within(dlg).getByLabelText('Destino de PRD-2')).toHaveValue('next')
    expect(within(dlg).getByLabelText('Destino de PRD-3')).toHaveValue('next')
    expect(within(dlg).getAllByRole('option', { name: 'Próximo sprint' })).toHaveLength(2)
    await userEvent.selectOptions(within(dlg).getByLabelText('Destino de PRD-3'), 'backlog')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Encerrar' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(body).toEqual({ items: { 'PRD-2': 'next', 'PRD-3': 'backlog' } })
    expect(inval).toHaveBeenCalledWith({ queryKey: ['sprint'] })
    expect(inval).toHaveBeenCalledWith({ queryKey: ['backlog'] })
    expect(await screen.findByText('Nenhum sprint ativo')).toBeInTheDocument()
  })

  it('erro ao encerrar mantém o diálogo aberto com a mensagem', async () => {
    mockFetch(routes(base, { 'POST /api/sprints/1/close': () => ({ status: 409, body: { error: 'só o sprint ativo pode ser encerrado' } }) }))
    wrap(<Sprint />)
    await userEvent.click(await screen.findByRole('button', { name: 'Encerrar sprint' }))
    const dlg = screen.getByRole('dialog')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Encerrar' }))
    expect(await within(dlg).findByRole('alert')).toHaveTextContent('só o sprint ativo pode ser encerrado')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('sem sprint ativo mostra o planejado', async () => {
    mockFetch(routes(null, { 'GET /api/sprint': () => ({ status: 204, headers: { 'X-Sprint-Planejado': '2' } }) }))
    const { unmount } = wrap(<Sprint />)
    expect(await screen.findByText('Nenhum sprint ativo')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Ir para o Backlog' })).toHaveAttribute('href', '/backlog')
    expect(screen.getByText('Sprint 2 está pronto para começar')).toBeInTheDocument()
    unmount()

    mockFetch(routes(null))
    wrap(<Sprint />)
    expect(await screen.findByText('Nenhum sprint ativo')).toBeInTheDocument()
    expect(screen.queryByText(/está pronto para começar/)).toBeNull()
  })
})
