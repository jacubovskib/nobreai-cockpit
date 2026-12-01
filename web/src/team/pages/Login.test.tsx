import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Login } from './Login'
import { mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

async function enter() {
  await userEvent.type(screen.getByLabelText('E-mail'), 'ana@x.com')
  await userEvent.type(screen.getByLabelText('Senha'), 'segredo123')
  await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
}

describe('Login', () => {
  it('401 mostra e-mail ou senha incorretos', async () => {
    mockFetch({ 'POST /api/login': () => ({ status: 401, body: { error: 'e-mail ou senha incorretos' } }) })
    wrap(<Login />, '/login')
    await enter()
    expect(await screen.findByRole('alert')).toHaveTextContent('e-mail ou senha incorretos')
  })
  it('429 mostra a mensagem do servidor', async () => {
    mockFetch({ 'POST /api/login': () => ({ status: 429, body: { error: 'muitas tentativas; tente de novo em alguns minutos' } }) })
    wrap(<Login />, '/login')
    await enter()
    expect(await screen.findByRole('alert')).toHaveTextContent('muitas tentativas; tente de novo em alguns minutos')
  })
  it('sucesso navega para /', async () => {
    const f = mockFetch({ 'POST /api/login': { id: 1 } })
    wrap(<Login />, '/login')
    await enter()
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/))
    const init = (f.mock.calls[0] as unknown as [string, RequestInit])[1]
    expect(JSON.parse(init.body as string)).toEqual({ email: 'ana@x.com', password: 'segredo123' })
  })
  it('com ?volta= navega de volta para a página', async () => {
    mockFetch({ 'POST /api/login': { id: 1 } })
    wrap(<Login />, '/login?volta=%2Fdispositivo%3Fcodigo%3DAB-12')
    await enter()
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent('/dispositivo?codigo=AB-12'))
  })
  it('?volta= para outro site é ignorado', async () => {
    mockFetch({ 'POST /api/login': { id: 1 } })
    wrap(<Login />, '/login?volta=%2F%2Fevil.com')
    await enter()
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/))
  })
})
