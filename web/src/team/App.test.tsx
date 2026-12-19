import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App } from './App'
import { CAN_MEMBRO, ana, beto, card, field, mockFetch, sprintBoardFixture, wrap } from './testutil'

beforeEach(() => localStorage.clear())
afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  const base = { 'GET /api/projects': [], 'GET /api/members': [], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }) }
  it('barra lateral com Produto e Engenharia e nome do time', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/settings': { name: 'Nobre Dev', key_prefix: 'NAC', stale_after_min: 10 } })
    wrap(<App />, '/')
    const nav = await screen.findByRole('navigation', { name: 'Principal' })
    expect(nav).toHaveTextContent('Produto')
    expect(nav).toHaveTextContent('Engenharia')
    expect(within(nav).getByRole('link', { name: 'Pulse do time' })).toHaveAttribute('href', '/pulse')
    expect(within(nav).getByRole('link', { name: 'Backlog' })).toHaveAttribute('href', '/backlog')
    expect(within(nav).getByRole('link', { name: 'Board dos agentes' })).toHaveAttribute('href', '/agentes')
    expect(screen.getByText('time · servidor do time')).toBeInTheDocument()
    expect(await screen.findByText('Nobre Dev')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Roadmap|Relatórios/ })).toBeNull()
  })
  it('/ vai para /pulse com sprint ativo', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/sprint': sprintBoardFixture })
    wrap(<App />, '/')
    expect(await screen.findByRole('heading', { level: 1, name: 'Pulse do time · Nobre Dev' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/pulse$/)
  })
  it('/ vai para /pulse sem sprint ativo', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/sprint': () => ({ status: 204, headers: { 'X-Sprint-Planejado': '2' } }) })
    wrap(<App />, '/')
    expect(await screen.findByRole('heading', { level: 1, name: /^Pulse do time/ })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/pulse$/)
  })
  it('barra lateral mostra Sprint ativo antes de Backlog', async () => {
    mockFetch({ ...base, 'GET /api/me': beto })
    wrap(<App />, '/agentes')
    const nav = await screen.findByRole('navigation', { name: 'Principal' })
    const sprint = within(nav).getByRole('link', { name: 'Sprint ativo' })
    expect(sprint).toHaveAttribute('href', '/sprint')
    const backlog = within(nav).getByRole('link', { name: 'Backlog' })
    expect(sprint.compareDocumentPosition(backlog) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
  it('rodapé mostra conectado e contagem', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/team-status': { members: 3, devices_synced: 2 } })
    wrap(<App />, '/')
    expect(await screen.findByText('servidor do time conectado')).toBeInTheDocument()
    expect(screen.getByText('3 membros · 2 nobred sincronizados')).toBeInTheDocument()
  })
  it('rodapé mostra sem conexão quando team-status falha', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/team-status': () => ({ status: 500, body: { error: 'erro interno' } }) })
    wrap(<App />, '/')
    expect(await screen.findByText('sem conexão com o servidor do time')).toBeInTheDocument()
    expect(screen.queryByText(/nobred sincronizados/)).toBeNull()
  })
  it('link Time aparece por can, não por papel', async () => {
    const rotas = base
    mockFetch({ ...rotas, 'GET /api/me': { ...beto, can: [...CAN_MEMBRO, 'configurar_time'] } })
    const a = wrap(<App />, '/')
    expect(await screen.findByRole('link', { name: 'Time' })).toBeInTheDocument()
    a.unmount()
    mockFetch({ ...rotas, 'GET /api/me': beto })
    wrap(<App />, '/')
    await screen.findByRole('heading', { level: 1, name: /^Pulse do time/ })
    expect(screen.queryByRole('link', { name: 'Time' })).toBeNull()
  })
  it('link de novo item aparece por can, não por papel', async () => {
    const rotas = base
    mockFetch({ ...rotas, 'GET /api/me': beto })
    const a = wrap(<App />, '/')
    expect(await screen.findByRole('link', { name: 'Nova história' })).toBeInTheDocument()
    a.unmount()
    mockFetch({ ...rotas, 'GET /api/me': { ...ana, can: ['configurar_time'] } })
    wrap(<App />, '/')
    await screen.findByRole('heading', { level: 1, name: /^Pulse do time/ })
    expect(screen.queryByRole('link', { name: 'Nova história' })).toBeNull()
  })
  it('logado em /login vai para a página inicial', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }) })
    wrap(<App />, '/login')
    expect(await screen.findByRole('heading', { level: 1, name: /^Pulse do time/ })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/pulse$/)
  })
  it('logado em /login?volta= com tab não sai do site', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }) })
    wrap(<App />, '/login?volta=%2F%09%2Fevil.com')
    expect(await screen.findByRole('heading', { level: 1, name: /^Pulse do time/ })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/pulse$/)
  })
  it('logado em /login?volta= do próprio site volta para a página', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/device/code/AB-12': { name: 'notebook-ana' } })
    wrap(<App />, '/login?volta=%2Fdispositivo%3Fcodigo%3DAB-12')
    expect(await screen.findByText('notebook-ana')).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent('/dispositivo?codigo=AB-12')
  })
  it('/redefinir/:token abre sem login', async () => {
    mockFetch({ 'GET /api/me': () => ({ status: 401, body: { error: 'faça login para continuar' } }), 'GET /api/resets/tok': { email: 'ana@x.com', name: 'Ana' } })
    wrap(<App />, '/redefinir/tok')
    expect(await screen.findByRole('heading', { name: 'Redefinir senha' })).toBeInTheDocument()
    expect(await screen.findByText('ana@x.com')).toBeInTheDocument()
  })
  it('falha no logout mostra erro e não navega', async () => {
    mockFetch({
      'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }),
      'POST /api/logout': () => ({ status: 500, body: { error: 'erro interno' } }),
    })
    wrap(<App />, '/agentes')
    await userEvent.click(await screen.findByRole('button', { name: 'Sair' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível sair')
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/agentes$/)
  })
  it('/dispositivo exige login e logado abre a aprovação', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/device/code/AB-12': { name: 'notebook-ana' } })
    wrap(<App />, '/dispositivo?codigo=AB-12')
    expect(await screen.findByText('notebook-ana')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Ligar' })).toBeInTheDocument()
  })

  describe('tema', () => {
    it('começa escuro, alterna para claro e guarda a escolha', async () => {
      mockFetch({ ...base, 'GET /api/me': beto })
      const { container } = wrap(<App />, '/agentes')
      const root = container.querySelector('.team-root')!
      expect(root).toHaveAttribute('data-theme', 'dark')
      await userEvent.click(await screen.findByRole('button', { name: 'Mudar para o tema claro' }))
      expect(root).toHaveAttribute('data-theme', 'light')
      expect(localStorage.getItem('nobre-teams-theme')).toBe('light')
      await userEvent.click(screen.getByRole('button', { name: 'Mudar para o tema escuro' }))
      expect(root).toHaveAttribute('data-theme', 'dark')
      expect(localStorage.getItem('nobre-teams-theme')).toBe('dark')
    })
    it('abre no tema guardado', async () => {
      localStorage.setItem('nobre-teams-theme', 'light')
      mockFetch({ ...base, 'GET /api/me': beto })
      const { container } = wrap(<App />, '/agentes')
      await screen.findByRole('button', { name: 'Mudar para o tema escuro' })
      expect(container.querySelector('.team-root')).toHaveAttribute('data-theme', 'light')
    })
    it('a raiz do tema envolve também as telas sem login', async () => {
      localStorage.setItem('nobre-teams-theme', 'light')
      mockFetch({ 'GET /api/me': () => ({ status: 401, body: { error: 'faça login para continuar' } }), 'GET /api/resets/tok': { email: 'ana@x.com', name: 'Ana' } })
      const { container } = wrap(<App />, '/redefinir/tok')
      const h = await screen.findByRole('heading', { name: 'Redefinir senha' })
      const root = container.querySelector('.team-root')!
      expect(root).toHaveAttribute('data-theme', 'light')
      expect(root).toContainElement(h)
    })
  })

  describe('caixa de entrada no topo', () => {
    const triagem = (o: object = {}) => ({
      id: 7, card_id: 2, card_key: 'PRD-2', card_title: 'Recuperar senha', project_id: 1, project_name: 'Produto', assignee_id: 2, assignee_name: 'Beto',
      status: 'done', summary: 'Falta definir a validade do link.', error: '', requested_by: 1, requested_by_name: 'Ana',
      requested_at: '2026-11-22T08:00:00Z', started_at: '2026-11-22T08:00:05Z', completed_at: '2026-11-22T08:01:00Z', seen_by_product_at: null, ...o,
    })
    // Servidor falso com estado: dispensar muda a próxima resposta de GET /api/triages.
    function server(initial: object[]) {
      let list = initial as { id: number; seen_by_product_at: string | null }[]
      return mockFetch({
        ...base, 'GET /api/me': beto, 'GET /api/inbox': { items: [], unread: 0 },
        'GET /api/triages': () => ({ body: list }),
        'POST /api/triages/7/seen': () => {
          list = list.map((t) => (t.id === 7 ? { ...t, seen_by_product_at: '2026-11-22T09:00:00Z' } : t))
          return { status: 204 }
        },
        'GET /api/cards/PRD-2/story': () => ({ status: 404, body: { error: 'não encontrado' } }),
      })
    }
    it('a triagem não vista conta no sino e não vira aviso no conteúdo', async () => {
      server([triagem()])
      wrap(<App />, '/agentes')
      expect(await screen.findByRole('button', { name: '1 aviso não lido' })).toBeInTheDocument()
      expect(screen.queryByText(/Resumo do agente/)).toBeNull()
      expect(screen.queryByRole('button', { name: 'Dispensar' })).toBeNull()
    })
    it('o popover mostra o resumo e dispensar tira a triagem', async () => {
      const f = server([triagem()])
      wrap(<App />, '/agentes')
      await userEvent.click(await screen.findByRole('button', { name: '1 aviso não lido' }))
      const pop = screen.getByRole('dialog', { name: 'Avisos' })
      expect(within(pop).getByText('Resumo do agente de Beto para PRD-2 (Recuperar senha)')).toBeInTheDocument()
      expect(within(pop).getByText('Falta definir a validade do link.')).toBeInTheDocument()
      await userEvent.click(within(pop).getByRole('button', { name: 'Dispensar' }))
      expect(await screen.findByRole('button', { name: 'Sem avisos novos' })).toBeInTheDocument()
      expect(f.mock.calls.some((c) => c[0] === '/api/triages/7/seen' && (c[1] as RequestInit).method === 'POST')).toBe(true)
      expect(screen.getByText('Nada novo')).toBeInTheDocument()
    })
    it('triagem com erro mostra o erro, e "Abrir história" leva à história e fecha o popover', async () => {
      server([triagem({ status: 'error', summary: '', error: 'agente sem resposta' })])
      wrap(<App />, '/agentes')
      await userEvent.click(await screen.findByRole('button', { name: '1 aviso não lido' }))
      const pop = screen.getByRole('dialog', { name: 'Avisos' })
      expect(within(pop).getByText('Erro no agente de Beto para PRD-2')).toBeInTheDocument()
      expect(within(pop).getByText('agente sem resposta')).toBeInTheDocument()
      const link = within(pop).getByRole('link', { name: 'Abrir história' })
      expect(link).toHaveAttribute('href', '/historia/PRD-2')
      await userEvent.click(link)
      expect(screen.getByTestId('loc')).toHaveTextContent(/^\/historia\/PRD-2$/)
      expect(screen.queryByRole('dialog', { name: 'Avisos' })).toBeNull()
    })
    it('triagem pendente ou já vista não conta; o link Assistente mostra as não vistas', async () => {
      server([triagem(), triagem({ id: 8, status: 'pending' }), triagem({ id: 9, seen_by_product_at: '2026-11-22T09:00:00Z' })])
      wrap(<App />, '/agentes')
      expect(await screen.findByRole('button', { name: '1 aviso não lido' })).toBeInTheDocument()
      expect(screen.getByRole('link', { name: /^Assistente/ })).toHaveTextContent('1 triagem não vista')
    })
  })

  describe('paleta de comandos', () => {
    const cards = [
      card({ id: 1, key: 'PRD-1', title: field('Login social') }),
      card({ id: 2, key: 'PRD-2', title: field('Recuperar senha'), is_item: true, type: 'historia' }),
    ]
    const rotas = { ...base, 'GET /api/cards': cards }
    const opcoes = () => within(screen.getByRole('listbox', { name: 'Resultados' })).getAllByRole('option').map((o) => o.textContent)
    it('Ctrl+K abre com as rotas e os cards; Esc fecha', async () => {
      mockFetch({ ...rotas, 'GET /api/me': { ...beto, can: [...CAN_MEMBRO, 'configurar_time'] } })
      wrap(<App />, '/sprint')
      await screen.findByRole('navigation', { name: 'Principal' })
      expect(screen.queryByRole('dialog', { name: 'Busca rápida' })).toBeNull()
      await userEvent.keyboard('{Control>}k{/Control}')
      const dlg = screen.getByRole('dialog', { name: 'Busca rápida' })
      expect(within(dlg).getByRole('combobox', { name: 'Buscar tela ou card' })).toHaveFocus()
      for (const nome of ['Pulse do time', 'Sprint ativo', 'Backlog', 'Assistente', 'Board dos agentes', 'Time', 'Nova história']) {
        expect(within(dlg).getByRole('option', { name: new RegExp(nome) })).toBeInTheDocument()
      }
      expect(await within(dlg).findByRole('option', { name: /PRD-2.*Recuperar senha/ })).toBeInTheDocument()
      await userEvent.keyboard('{Escape}')
      expect(screen.queryByRole('dialog', { name: 'Busca rápida' })).toBeNull()
    })
    it('o botão de busca do topo e ⌘K também abrem', async () => {
      mockFetch({ ...rotas, 'GET /api/me': beto })
      wrap(<App />, '/sprint')
      await userEvent.click(await screen.findByRole('button', { name: 'Buscar' }))
      expect(screen.getByRole('dialog', { name: 'Busca rápida' })).toBeInTheDocument()
      await userEvent.keyboard('{Escape}')
      await userEvent.keyboard('{Meta>}k{/Meta}')
      expect(screen.getByRole('dialog', { name: 'Busca rápida' })).toBeInTheDocument()
    })
    it('só busca os cards quando a paleta abre', async () => {
      const f = mockFetch({ ...rotas, 'GET /api/me': beto, 'GET /api/sprint': sprintBoardFixture })
      wrap(<App />, '/sprint')
      await screen.findByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })
      expect(f.mock.calls.some((c) => c[0] === '/api/cards')).toBe(false)
      await userEvent.keyboard('{Control>}k{/Control}')
      await screen.findByRole('option', { name: /PRD-1/ })
      expect(f.mock.calls.filter((c) => c[0] === '/api/cards')).toHaveLength(1)
    })
    it('filtra por título e por chave', async () => {
      mockFetch({ ...rotas, 'GET /api/me': beto })
      wrap(<App />, '/sprint')
      await screen.findByRole('navigation', { name: 'Principal' })
      await userEvent.keyboard('{Control>}k{/Control}')
      await screen.findByRole('option', { name: /PRD-1/ })
      const campo = screen.getByRole('combobox', { name: 'Buscar tela ou card' })
      await userEvent.type(campo, 'senha')
      expect(opcoes()).toEqual(['PRD-2Recuperar senhaHistória'])
      await userEvent.clear(campo)
      await userEvent.type(campo, 'prd-1')
      expect(opcoes()).toEqual(['PRD-1Login socialCard'])
      await userEvent.clear(campo)
      await userEvent.type(campo, 'back')
      expect(opcoes()).toEqual(['BacklogProduto'])
      await userEvent.clear(campo)
      await userEvent.type(campo, 'zzz')
      expect(screen.queryByRole('option')).toBeNull()
      expect(screen.getByText('Nenhum resultado encontrado')).toBeInTheDocument()
    })
    it('Enter abre a história de um item de produto e fecha a paleta', async () => {
      mockFetch({ ...rotas, 'GET /api/me': beto })
      wrap(<App />, '/sprint')
      await screen.findByRole('navigation', { name: 'Principal' })
      await userEvent.keyboard('{Control>}k{/Control}')
      await screen.findByRole('option', { name: /PRD-1/ })
      await userEvent.type(screen.getByRole('combobox', { name: 'Buscar tela ou card' }), 'senha{Enter}')
      expect(screen.getByTestId('loc')).toHaveTextContent(/^\/historia\/PRD-2$/)
      expect(screen.queryByRole('dialog', { name: 'Busca rápida' })).toBeNull()
    })
    it('card que não é item de produto abre em /card', async () => {
      mockFetch({ ...rotas, 'GET /api/me': beto })
      wrap(<App />, '/sprint')
      await screen.findByRole('navigation', { name: 'Principal' })
      await userEvent.keyboard('{Control>}k{/Control}')
      await userEvent.click(await screen.findByRole('option', { name: /PRD-1/ }))
      expect(screen.getByTestId('loc')).toHaveTextContent(/^\/card\/PRD-1$/)
    })
    it('setas mudam a opção marcada e Enter navega para ela', async () => {
      mockFetch({ ...rotas, 'GET /api/me': beto })
      wrap(<App />, '/sprint')
      await screen.findByRole('navigation', { name: 'Principal' })
      await userEvent.keyboard('{Control>}k{/Control}')
      const marcada = () => screen.getByRole('option', { selected: true })
      expect(marcada()).toHaveTextContent('Pulse do time')
      await userEvent.keyboard('{ArrowDown}')
      expect(marcada()).toHaveTextContent('Sprint ativo')
      await userEvent.keyboard('{ArrowDown}')
      expect(marcada()).toHaveTextContent('Backlog')
      expect(screen.getByRole('combobox')).toHaveAttribute('aria-activedescendant', marcada().id)
      await userEvent.keyboard('{ArrowDown}{ArrowUp}{ArrowUp}')
      expect(marcada()).toHaveTextContent('Sprint ativo')
      await userEvent.keyboard('{ArrowDown}{Enter}')
      expect(screen.getByTestId('loc')).toHaveTextContent(/^\/backlog$/)
    })
    it('respeita a permissão: sem can não lista Time nem Nova história', async () => {
      mockFetch({ ...rotas, 'GET /api/me': { ...beto, can: [] } })
      wrap(<App />, '/sprint')
      await screen.findByRole('navigation', { name: 'Principal' })
      await userEvent.keyboard('{Control>}k{/Control}')
      const dlg = screen.getByRole('dialog', { name: 'Busca rápida' })
      expect(within(dlg).getByRole('option', { name: /Backlog/ })).toBeInTheDocument()
      expect(within(dlg).queryByRole('option', { name: /Time/ })).toBeNull()
      expect(within(dlg).queryByRole('option', { name: /Nova história/ })).toBeNull()
    })
  })

  describe('gaveta da barra lateral', () => {
    it('o botão de menu abre e fecha; navegar fecha', async () => {
      mockFetch({ ...base, 'GET /api/me': beto })
      const { container } = wrap(<App />, '/agentes')
      const botao = await screen.findByRole('button', { name: 'Abrir menu' })
      const lateral = container.querySelector('.team-sidebar')!
      expect(botao).toHaveAttribute('aria-expanded', 'false')
      expect(lateral).not.toHaveClass('open')
      await userEvent.click(botao)
      expect(botao).toHaveAttribute('aria-expanded', 'true')
      expect(lateral).toHaveClass('open')
      await userEvent.click(screen.getByRole('link', { name: 'Backlog' }))
      expect(lateral).not.toHaveClass('open')
      expect(botao).toHaveAttribute('aria-expanded', 'false')
    })
  })
  it('"Nova história" fica no topo e leva a /novo', async () => {
    mockFetch({ ...base, 'GET /api/me': beto })
    wrap(<App />, '/agentes')
    const link = await screen.findByRole('link', { name: 'Nova história' })
    expect(link).toHaveAttribute('href', '/novo')
    expect(screen.getByRole('banner')).toContainElement(link)
    expect(screen.getByRole('banner')).toContainElement(screen.getByRole('button', { name: 'Sem avisos novos' }))
  })
})
