import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App } from './App'
import { CAN_MEMBRO, ana, beto, mockFetch, wrap } from './testutil'

afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  it('link Time aparece por can, não por papel', async () => {
    const rotas = { 'GET /api/projects': [], 'GET /api/members': [], 'GET /api/cards': [] }
    mockFetch({ ...rotas, 'GET /api/me': { ...beto, can: [...CAN_MEMBRO, 'configurar_time'] } })
    const a = wrap(<App />, '/')
    expect(await screen.findByRole('link', { name: 'Time' })).toBeInTheDocument()
    a.unmount()
    mockFetch({ ...rotas, 'GET /api/me': beto })
    wrap(<App />, '/')
    await screen.findByRole('heading', { name: 'Board' })
    expect(screen.queryByRole('link', { name: 'Time' })).toBeNull()
  })
  it('link de novo item aparece por can, não por papel', async () => {
    const rotas = { 'GET /api/projects': [], 'GET /api/members': [], 'GET /api/cards': [] }
    mockFetch({ ...rotas, 'GET /api/me': beto })
    const a = wrap(<App />, '/')
    expect(await screen.findByRole('link', { name: 'Nova história' })).toBeInTheDocument()
    a.unmount()
    mockFetch({ ...rotas, 'GET /api/me': { ...ana, can: ['configurar_time'] } })
    wrap(<App />, '/')
    await screen.findByRole('heading', { name: 'Board' })
    expect(screen.queryByRole('link', { name: 'Nova história' })).toBeNull()
  })
  it('logado em /login vai para o board', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [] })
    wrap(<App />, '/login')
    expect(await screen.findByRole('heading', { name: 'Board' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/)
  })
  it('logado em /login?volta= com tab não sai do site', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [] })
    wrap(<App />, '/login?volta=%2F%09%2Fevil.com')
    expect(await screen.findByRole('heading', { name: 'Board' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/)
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
      'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [],
      'POST /api/logout': () => ({ status: 500, body: { error: 'erro interno' } }),
    })
    wrap(<App />, '/')
    await userEvent.click(await screen.findByRole('button', { name: 'Sair' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível sair')
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/)
  })
  it('/dispositivo exige login e logado abre a aprovação', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/device/code/AB-12': { name: 'notebook-ana' } })
    wrap(<App />, '/dispositivo?codigo=AB-12')
    expect(await screen.findByText('notebook-ana')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Ligar' })).toBeInTheDocument()
  })
})
