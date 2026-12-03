import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App } from './App'
import { CAN_MEMBRO, ana, beto, mockFetch, sprintBoardFixture, wrap } from './testutil'

afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  const base = { 'GET /api/projects': [], 'GET /api/members': [], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }) }
  it('barra lateral com Produto e Engenharia e nome do time', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/settings': { name: 'Nobre Dev', key_prefix: 'NAC', stale_after_min: 10 } })
    wrap(<App />, '/')
    const nav = await screen.findByRole('navigation', { name: 'Principal' })
    expect(nav).toHaveTextContent('Produto')
    expect(nav).toHaveTextContent('Engenharia')
    expect(within(nav).getByRole('link', { name: 'Backlog' })).toHaveAttribute('href', '/backlog')
    expect(within(nav).getByRole('link', { name: 'Board dos agentes' })).toHaveAttribute('href', '/agentes')
    expect(screen.getByText('time · servidor do time')).toBeInTheDocument()
    expect(await screen.findByText('Nobre Dev')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Roadmap|Relatórios/ })).toBeNull()
  })
  it('/ vai para /sprint com sprint ativo', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/sprint': sprintBoardFixture })
    wrap(<App />, '/')
    expect(await screen.findByRole('heading', { level: 1, name: 'Sprint 1 · Nobre Dev' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/sprint$/)
  })
  it('/ vai para /agentes sem sprint ativo', async () => {
    mockFetch({ ...base, 'GET /api/me': beto, 'GET /api/sprint': () => ({ status: 204, headers: { 'X-Sprint-Planejado': '2' } }) })
    wrap(<App />, '/')
    expect(await screen.findByRole('heading', { name: 'Board dos agentes' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/agentes$/)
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
    await screen.findByRole('heading', { name: 'Board dos agentes' })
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
    await screen.findByRole('heading', { name: 'Board dos agentes' })
    expect(screen.queryByRole('link', { name: 'Nova história' })).toBeNull()
  })
  it('logado em /login vai para o board', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }) })
    wrap(<App />, '/login')
    expect(await screen.findByRole('heading', { name: 'Board dos agentes' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/agentes$/)
  })
  it('logado em /login?volta= com tab não sai do site', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [], 'GET /api/sprint': () => ({ status: 204 }) })
    wrap(<App />, '/login?volta=%2F%09%2Fevil.com')
    expect(await screen.findByRole('heading', { name: 'Board dos agentes' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/agentes$/)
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
})
