import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useNavigate } from 'react-router-dom'
import { Sprint } from './Sprint'
import { sprintBoardKey } from '../queries'
import { CAN_MEMBRO, ana, beto, mockFetch, sprintBoardFixture, storyFixture, wrap } from '../testutil'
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
    // O cartão abre a gaveta sobre o Sprint; a tela cheia fica em /historia/PRD-1.
    expect(p1).toHaveAttribute('href', '/sprint?historia=PRD-1')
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
    const barra = within(resumo).getByRole('progressbar', { name: 'Custo de IA contra o orçamento' })
    expect(barra.firstElementChild).toHaveClass('team-progress-warn')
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

  it('filtro por épico soma com os outros e tem "Sem épico"', async () => {
    const outro: SprintBoardItem = { ...base.items[2], key: 'PRD-4', title: 'Painel', epic_key: 'PRD-8', epic_title: 'Relatórios', epic_color: 'verde' }
    mockFetch(routes({ ...base, items: [...base.items, outro] }))
    wrap(<Sprint />)
    const sel = await screen.findByRole('combobox', { name: 'Filtrar por épico' })
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Todos os épicos', 'Acesso', 'Relatórios', 'Sem épico'])

    await userEvent.selectOptions(sel, 'PRD-9')
    expect(cartao('PRD-1')).toBeInTheDocument()
    expect(cartao('PRD-2')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /PRD-3\b/ })).toBeNull()
    expect(screen.queryByRole('link', { name: /PRD-4\b/ })).toBeNull()
    expect(coluna('A fazer')).toHaveTextContent('Nenhuma história com esse filtro.')

    await userEvent.click(screen.getByRole('button', { name: 'Só com pergunta para produto' }))
    expect(cartao('PRD-2')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /PRD-1\b/ })).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Só com pergunta para produto' }))

    await userEvent.selectOptions(sel, 'Sem épico')
    expect(cartao('PRD-3')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /PRD-1\b/ })).toBeNull()
    expect(screen.queryByRole('link', { name: /PRD-4\b/ })).toBeNull()
  })

  it('sem épico nos itens não mostra o filtro de épico', async () => {
    mockFetch(routes({ ...base, items: [base.items[2]] }))
    wrap(<Sprint />)
    await screen.findByRole('heading', { level: 1 })
    expect(screen.queryByRole('combobox', { name: 'Filtrar por épico' })).toBeNull()
  })

  it('alterna entre quadro e lista, com os filtros valendo na lista', async () => {
    mockFetch(routes())
    wrap(<Sprint />)
    const modo = await screen.findByRole('group', { name: 'Visualização' })
    expect(within(modo).getByRole('button', { name: 'Quadro' })).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(within(modo).getByRole('button', { name: 'Lista' }))
    expect(within(modo).getByRole('button', { name: 'Lista' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByRole('region', { name: 'A fazer' })).toBeNull()

    const tabela = screen.getByRole('table', { name: 'Histórias do sprint' })
    expect(within(tabela).getAllByRole('row')).toHaveLength(4) // cabeçalho e três histórias
    const link = within(tabela).getByRole('link', { name: 'PRD-2 Recuperar senha' })
    expect(link).toHaveAttribute('href', '/sprint?historia=PRD-2')
    const linha = link.closest('tr')!
    expect(linha).toHaveTextContent('Revisão')
    expect(linha).toHaveTextContent('Acesso')
    expect(linha).toHaveTextContent('Beto')
    expect(linha).toHaveTextContent('Codex')
    expect(linha).toHaveTextContent('5 pts')
    expect(linha).toHaveTextContent('pergunta para produto')
    expect(linha).not.toHaveTextContent(/US\$/)

    await userEvent.click(screen.getByRole('button', { name: 'Só com pergunta para produto' }))
    expect(within(tabela).getAllByRole('row')).toHaveLength(2)
    await userEvent.click(within(modo).getByRole('button', { name: 'Quadro' }))
    expect(coluna('Revisão')).toHaveTextContent('1 · 5 pts')
    expect(coluna('Concluído')).toHaveTextContent('Nenhuma história com esse filtro.')
  })

  it('épico: a cor fica só no ponto; o nome usa a cor de texto do tema (quadro e lista)', async () => {
    mockFetch(routes())
    wrap(<Sprint />)
    await screen.findByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })
    const confere = (dentro: HTMLElement) => {
      const nome = within(dentro).getByText('Acesso')
      expect(nome.getAttribute('style')).toBeNull()
      const ponto = nome.querySelector('.team-epic-dot') as HTMLElement
      expect(ponto).toHaveAttribute('aria-hidden', 'true')
      expect(ponto.style.getPropertyValue('--team-epic')).toBe('#4a7fd4')
    }
    confere(cartao('PRD-1'))
    await userEvent.click(screen.getByRole('button', { name: 'Lista' }))
    confere(screen.getByRole('link', { name: 'PRD-1 Login social' }).closest('tr')!)
  })

  it('sem dado nenhum, o erro ao carregar ocupa a tela', async () => {
    mockFetch(routes(base, { 'GET /api/sprint': () => ({ status: 500, body: { error: 'falhou no servidor' } }) }))
    wrap(<Sprint />)
    expect(await screen.findByRole('alert')).toHaveTextContent('falhou no servidor')
    expect(screen.queryByRole('heading', { level: 1 })).toBeNull()
  })

  describe('gaveta da história', () => {
    const comHistoria = () => routes(base, {
      'GET /api/cards/PRD-2/story': storyFixture,
      'GET /api/projects': [],
      'GET /api/cards': [],
      'GET /api/sprints': [base.sprint],
    })
    const loc = () => screen.getByTestId('loc').textContent

    it('clicar no cartão abre a gaveta com o Sprint atrás e o estado na URL', async () => {
      mockFetch(comHistoria())
      wrap(<Sprint />, '/sprint')
      await screen.findByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })
      expect(screen.queryByRole('dialog')).toBeNull()
      await userEvent.click(cartao('PRD-2'))
      expect(loc()).toBe('/sprint?historia=PRD-2')
      const dlg = screen.getByRole('dialog', { name: 'História PRD-2' })
      expect(dlg).toHaveAttribute('aria-modal', 'true')
      expect(dlg).toContainElement(document.activeElement as HTMLElement)
      // O título da história é h2: o h1 continua sendo o do Sprint.
      expect(await within(dlg).findByRole('heading', { level: 2, name: 'Recuperar senha' })).toBeInTheDocument()
      expect(screen.getByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })).toBeInTheDocument()
      expect(within(dlg).queryByRole('navigation', { name: 'Trilha' })).toBeNull()
      expect(within(dlg).getByRole('group', { name: 'Metadados' })).toHaveTextContent('Pontos 5')
      expect(within(dlg).getByRole('region', { name: 'Critérios de aceite' })).toHaveTextContent('1 de 2')
      expect(within(dlg).getByRole('region', { name: 'Perguntas entre produto e dev' })).toBeInTheDocument()
      expect(within(dlg).getByRole('complementary', { name: 'Lateral da história' })).toBeInTheDocument()
      expect(within(dlg).getByRole('link', { name: 'Tela cheia' })).toHaveAttribute('href', '/historia/PRD-2')
    })

    it('abre pela URL e fecha com Esc, com o botão Fechar e com clique fora', async () => {
      mockFetch(comHistoria())
      wrap(<Sprint />, '/sprint?historia=PRD-2')
      const dlg = await screen.findByRole('dialog', { name: 'História PRD-2' })
      await within(dlg).findByRole('heading', { level: 2, name: 'Recuperar senha' })
      await userEvent.keyboard('{Escape}')
      expect(screen.queryByRole('dialog')).toBeNull()
      expect(loc()).toBe('/sprint')

      await userEvent.click(cartao('PRD-2'))
      await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Fechar' }))
      expect(screen.queryByRole('dialog')).toBeNull()
      expect(loc()).toBe('/sprint')

      await userEvent.click(cartao('PRD-2'))
      await userEvent.click(screen.getByRole('dialog').parentElement!)
      expect(screen.queryByRole('dialog')).toBeNull()
      expect(loc()).toBe('/sprint')
    })

    it('Esc no editor de metadados fecha o editor, não a gaveta', async () => {
      mockFetch(comHistoria())
      wrap(<Sprint />, '/sprint?historia=PRD-2')
      const dlg = await screen.findByRole('dialog', { name: 'História PRD-2' })
      await userEvent.click(await within(dlg).findByRole('button', { name: 'Prioridade média' }))
      expect(within(dlg).getByRole('combobox', { name: 'Prioridade' })).toBeInTheDocument()
      await userEvent.keyboard('{Escape}')
      expect(within(dlg).queryByRole('combobox', { name: 'Prioridade' })).toBeNull()
      expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()

      await userEvent.click(within(dlg).getByRole('button', { name: 'Pontos 5' }))
      await userEvent.keyboard('{Escape}')
      expect(within(dlg).queryByRole('spinbutton', { name: 'Pontos' })).toBeNull()
      expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
    })

    it('diálogo de dentro da gaveta fecha sozinho com Esc', async () => {
      mockFetch(comHistoria())
      wrap(<Sprint />, '/sprint?historia=PRD-2')
      const gaveta = await screen.findByRole('dialog', { name: 'História PRD-2' })
      await userEvent.click(await within(gaveta).findByRole('button', { name: 'Aceitar' }))
      expect(screen.getByRole('dialog', { name: 'Aceitar PRD-2 e mover para Concluído?' })).toBeInTheDocument()
      await userEvent.keyboard('{Escape}')
      expect(screen.queryByRole('dialog', { name: 'Aceitar PRD-2 e mover para Concluído?' })).toBeNull()
      expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
      expect(loc()).toBe('/sprint?historia=PRD-2')
    })

    it('com o foco perdido (botão que virou campo), Tab volta para a gaveta e Esc ainda fecha', async () => {
      mockFetch(comHistoria())
      wrap(<Sprint />, '/sprint?historia=PRD-2')
      const dlg = await screen.findByRole('dialog', { name: 'História PRD-2' })
      await userEvent.click(await within(dlg).findByRole('button', { name: 'Editar objetivo' }))
      expect(document.body).toHaveFocus()
      await userEvent.keyboard('{Tab}')
      expect(dlg).toContainElement(document.activeElement as HTMLElement)
      ;(document.activeElement as HTMLElement).blur()
      await userEvent.keyboard('{Escape}')
      expect(screen.queryByRole('dialog')).toBeNull()
      expect(loc()).toBe('/sprint')
    })

    it('história que não existe mostra o erro e deixa fechar', async () => {
      mockFetch(routes())
      wrap(<Sprint />, '/sprint?historia=PRD-99')
      const dlg = await screen.findByRole('dialog', { name: 'História PRD-99' })
      expect(await within(dlg).findByRole('alert')).toBeInTheDocument()
      await userEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
      expect(loc()).toBe('/sprint')
    })

    it('recarga do sprint que falha mantém o quadro e a gaveta, com o aviso no topo', async () => {
      let falha = false
      mockFetch({ ...comHistoria(), 'GET /api/sprint': () => (falha ? { status: 500, body: { error: 'falhou no servidor' } } : { body: base }) })
      const { qc } = wrap(<Sprint />, '/sprint?historia=PRD-2')
      const dlg = await screen.findByRole('dialog', { name: 'História PRD-2' })
      const resposta = await within(dlg).findByRole('textbox', { name: 'Sua resposta' })
      await userEvent.type(resposta, 'Vale sim')
      falha = true
      await qc.refetchQueries({ queryKey: sprintBoardKey })
      await waitFor(() => expect(qc.getQueryState(sprintBoardKey)?.status).toBe('error'))
      expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
      expect(within(screen.getByRole('dialog', { name: 'História PRD-2' })).getByLabelText('Sua resposta')).toHaveValue('Vale sim')
      expect(resposta).toBeInTheDocument()
      await userEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
      expect(screen.getByRole('alert')).toHaveTextContent('falhou no servidor')
      expect(screen.getByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })).toBeInTheDocument()
      expect(cartao('PRD-2')).toBeInTheDocument()
    })

    it('fechar a gaveta não deixa a história no histórico: Voltar não reabre', async () => {
      function Voltar() {
        const nav = useNavigate()
        return <button type="button" onClick={() => nav(-1)}>voltar no histórico</button>
      }
      mockFetch(comHistoria())
      wrap(<><Sprint /><Voltar /></>, '/sprint')
      await screen.findByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })
      await userEvent.click(cartao('PRD-2'))
      await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Fechar' }))
      expect(loc()).toBe('/sprint')
      await userEvent.click(screen.getByRole('button', { name: 'voltar no histórico' }))
      expect(loc()).toBe('/sprint')
      expect(screen.queryByRole('dialog')).toBeNull()
    })

    describe('texto em edição', () => {
      const abre = async () => {
        mockFetch(comHistoria())
        wrap(<Sprint />, '/sprint?historia=PRD-2')
        const dlg = await screen.findByRole('dialog', { name: 'História PRD-2' })
        await within(dlg).findByRole('heading', { level: 2, name: 'Recuperar senha' })
        return dlg
      }
      const fundo = (dlg: HTMLElement) => dlg.parentElement!
      // Clique no fundo e Esc (com o foco fora do campo) não fecham; o botão Fechar fecha.
      const naoFecha = async (dlg: HTMLElement) => {
        await userEvent.click(fundo(dlg))
        expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
        dlg.focus()
        await userEvent.keyboard('{Escape}')
        expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
        // Com o foco perdido para o body, o Esc do documento também não fecha.
        ;(document.activeElement as HTMLElement).blur()
        await userEvent.keyboard('{Escape}')
        expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
        expect(loc()).toBe('/sprint?historia=PRD-2')
      }

      it('"Sua resposta" com texto: clique fora e Esc não fecham; Fechar fecha', async () => {
        const dlg = await abre()
        const campo = within(dlg).getByRole('textbox', { name: 'Sua resposta' })
        await userEvent.type(campo, 'Vale sim')
        await naoFecha(dlg)
        expect(campo).toHaveValue('Vale sim')
        await userEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
        expect(screen.queryByRole('dialog')).toBeNull()
        expect(loc()).toBe('/sprint')
      })

      it('"Perguntar ao dev" com texto segura a gaveta', async () => {
        const dlg = await abre()
        await userEvent.click(within(dlg).getByRole('button', { name: 'Perguntar ao dev' }))
        await userEvent.type(within(dlg).getByRole('textbox', { name: 'Pergunta para o dev' }), 'Falta o quê?')
        await naoFecha(dlg)
        expect(within(dlg).getByRole('textbox', { name: 'Pergunta para o dev' })).toHaveValue('Falta o quê?')
      })

      it('objetivo alterado segura a gaveta', async () => {
        const dlg = await abre()
        await userEvent.click(within(dlg).getByRole('button', { name: 'Editar objetivo' }))
        await userEvent.type(within(dlg).getByRole('textbox', { name: 'Objetivo' }), ' e mais')
        await naoFecha(dlg)
        expect(within(dlg).getByRole('textbox', { name: 'Objetivo' })).toHaveValue('Entrar com Google e mais')
      })

      it('critérios alterados seguram a gaveta', async () => {
        const dlg = await abre()
        await userEvent.click(within(dlg).getByRole('button', { name: 'Editar critérios' }))
        await userEvent.type(within(dlg).getByRole('textbox', { name: 'Critério 2' }), ' cravada')
        await naoFecha(dlg)
        expect(within(dlg).getByRole('textbox', { name: 'Critério 2' })).toHaveValue('Link expira em 1 hora cravada')
      })

      it('editor aberto sem mudança não segura a gaveta', async () => {
        const dlg = await abre()
        await userEvent.click(within(dlg).getByRole('button', { name: 'Editar critérios' }))
        await userEvent.click(fundo(dlg))
        expect(screen.queryByRole('dialog')).toBeNull()
      })

      it('Esc dentro de um campo de texto só tira o foco do campo; o seguinte fecha se nada mudou', async () => {
        const dlg = await abre()
        const campo = within(dlg).getByRole('textbox', { name: 'Sua resposta' })
        await userEvent.click(campo)
        await userEvent.keyboard('{Escape}')
        expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
        expect(campo).not.toHaveFocus()
        expect(dlg).toContainElement(document.activeElement as HTMLElement)
        await userEvent.keyboard('{Escape}')
        expect(screen.queryByRole('dialog')).toBeNull()
      })

      it('Devolver com motivo digitado: clique fora e Esc não fecham o diálogo; Voltar fecha', async () => {
        const gaveta = await abre()
        await userEvent.click(within(gaveta).getByRole('button', { name: 'Devolver' }))
        const dlg = screen.getByRole('dialog', { name: 'Devolver PRD-2 ao dev' })
        await userEvent.type(within(dlg).getByRole('textbox', { name: 'Motivo' }), 'O link não expira')
        // fireEvent: o fundo do diálogo fica dentro da gaveta, e o clique não pode chegar a mais nada.
        fireEvent.mouseDown(fundo(dlg))
        await userEvent.keyboard('{Escape}')
        expect(within(screen.getByRole('dialog', { name: 'Devolver PRD-2 ao dev' })).getByRole('textbox', { name: 'Motivo' })).toHaveValue('O link não expira')
        await userEvent.click(within(dlg).getByRole('button', { name: 'Voltar' }))
        expect(screen.queryByRole('dialog', { name: 'Devolver PRD-2 ao dev' })).toBeNull()
        expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
      })

      it('Devolver sem motivo fecha com clique fora', async () => {
        const gaveta = await abre()
        await userEvent.click(within(gaveta).getByRole('button', { name: 'Devolver' }))
        fireEvent.mouseDown(fundo(screen.getByRole('dialog', { name: 'Devolver PRD-2 ao dev' })))
        expect(screen.queryByRole('dialog', { name: 'Devolver PRD-2 ao dev' })).toBeNull()
        expect(screen.getByRole('dialog', { name: 'História PRD-2' })).toBeInTheDocument()
      })
    })
  })
})
