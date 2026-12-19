import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import userEvent from '@testing-library/user-event'
import { Login } from './Login'
import { voltaPara } from '../ui'
import { Probe, mockFetch, wrap } from '../testutil'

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
    const { qc } = wrap(<Login />, '/login')
    expect(screen.getByRole('button', { name: 'Entrar' })).toBeInTheDocument()
    await waitFor(() => expect(qc.getQueryState(['setup-status'])?.status).toBe('error'))
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/login$/)
  })
  it('resposta antiga do cache não leva ao /setup depois de concluído', async () => {
    mockFetch({ 'GET /api/setup/status': () => ({ status: 404, body: { error: 'setup já concluído' } }) })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    qc.setQueryData(['setup-status'], { open: true })
    render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/login']}><Login /><Probe /></MemoryRouter></QueryClientProvider>)
    await waitFor(() => expect(qc.getQueryState(['setup-status'])?.status).toBe('error'))
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/login$/)
  })
  it('com ?entrar o formulário fica, mesmo com o setup aberto', async () => {
    mockFetch({ 'GET /api/setup/status': { open: true } })
    const { qc } = wrap(<Login />, '/login?entrar=1')
    await waitFor(() => expect(qc.getQueryState(['setup-status'])?.status).toBe('success'))
    expect(screen.getByRole('button', { name: 'Entrar' })).toBeInTheDocument()
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/login\?entrar=1$/)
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
  it('mostra a marca e um único título', async () => {
    mockFetch({ 'GET /api/setup/status': () => ({ status: 404, body: { error: 'não encontrado' } }) })
    wrap(<Login />, '/login')
    expect(await screen.findByText('Nobre Teams')).toBeInTheDocument()
    expect(screen.getAllByRole('heading').map((h) => h.textContent)).toEqual(['Entrar'])
    expect(screen.getByRole('main')).toBeInTheDocument()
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
