import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Login } from './Login'
import { voltaPara } from '../ui'
import { mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

async function enter() {
  await userEvent.type(screen.getByLabelText('E-mail'), 'ana@x.com')
  await userEvent.type(screen.getByLabelText('Senha'), 'segredo123')
  await userEvent.click(screen.getByRole('button', { name: 'Entrar' }))
}

describe('Login', () => {
  it('status do setup 200 redireciona para /setup', async () => {
    mockFetch({ 'GET /api/setup/status': { open: true } })
    wrap(<Login />, '/login')
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent(/^\/setup$/))
  })
  it('status do setup 404 mostra o formulário normal', async () => {
    mockFetch({ 'GET /api/setup/status': () => ({ status: 404, body: { error: 'setup já concluído' } }) })
    wrap(<Login />, '/login')
    expect(screen.getByRole('button', { name: 'Entrar' })).toBeInTheDocument()
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/login$/)
  })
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
    const init = (f.mock.calls.find((c) => c[0] === '/api/login') as unknown as [string, RequestInit])[1]
    expect(JSON.parse(init.body as string)).toEqual({ email: 'ana@x.com', password: 'segredo123' })
  })
  it('com ?volta= navega de volta para a página', async () => {
    mockFetch({ 'POST /api/login': { id: 1 } })
    wrap(<Login />, '/login?volta=%2Fdispositivo%3Fcodigo%3DAB-12')
    await enter()
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent('/dispositivo?codigo=AB-12'))
  })
  it('?volta= com tab ou quebra de linha não escapa para outro site', async () => {
    mockFetch({ 'POST /api/login': { id: 1 } })
    wrap(<Login />, '/login?volta=%2F%09%2Fevil.com')
    await enter()
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/))
  })
  it('?volta= para outro site é ignorado', async () => {
    mockFetch({ 'POST /api/login': { id: 1 } })
    wrap(<Login />, '/login?volta=%2F%2Fevil.com')
    await enter()
    await waitFor(() => expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/))
  })
})

describe('voltaPara', () => {
  const volta = (raw: string) => voltaPara(new URLSearchParams({ volta: raw }))
  it('aceita caminho do próprio site, com busca e âncora', () => {
    expect(volta('/dispositivo?codigo=AB-12')).toBe('/dispositivo?codigo=AB-12')
    expect(volta('/card/PRD-1#perguntas')).toBe('/card/PRD-1#perguntas')
  })
  it.each(['/\t/evil.com', '/\n/evil.com', '/\r/evil.com', '/\\evil.com', '//evil.com', 'https://evil.com', 'javascript:alert(1)', 'http://[', '', '/.//evil.com', '/x/..//evil.com', '/%2e//evil.com'])(
    'recusa %j', (raw) => expect(volta(raw)).toBe('/'),
  )
  it('sem ?volta= vai para o board', () => expect(voltaPara(new URLSearchParams())).toBe('/'))
})
