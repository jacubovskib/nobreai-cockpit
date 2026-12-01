import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App } from './App'
import { ana, mockFetch, wrap } from './testutil'

afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  it('logado em /login vai para o board', async () => {
    mockFetch({ 'GET /api/me': ana, 'GET /api/projects': [], 'GET /api/members': [ana], 'GET /api/cards': [] })
    wrap(<App />, '/login')
    expect(await screen.findByRole('heading', { name: 'Board' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/)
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
