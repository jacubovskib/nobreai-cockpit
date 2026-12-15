import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { Setup } from './Setup'
import { mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const ui = <Routes><Route path="/setup" element={<Setup />} /><Route path="/" element={<p>board</p>} /></Routes>

async function fill() {
  await userEvent.type(await screen.findByLabelText('Token de boot'), 'tok-123')
  await userEvent.type(screen.getByLabelText('Nome'), 'Ana')
  await userEvent.type(screen.getByLabelText('E-mail'), 'ana@x.com')
  await userEvent.type(screen.getByLabelText('Senha'), 'segredo-longo-1')
  await userEvent.click(screen.getByRole('button', { name: 'Criar administrador' }))
}

describe('Setup', () => {
  it('envia os 4 campos e navega para / no sucesso', async () => {
    const f = mockFetch({ 'GET /api/setup/status': { open: true }, 'POST /api/setup': { id: 1 } })
    wrap(ui, '/setup')
    await fill()
    await waitFor(() => expect(screen.getByText('board')).toBeInTheDocument())
    const call = f.mock.calls.find((c) => (c[1] as RequestInit | undefined)?.method === 'POST') as unknown as [string, RequestInit]
    expect(call[0]).toBe('/api/setup')
    expect(JSON.parse(call[1].body as string)).toEqual({ token: 'tok-123', name: 'Ana', email: 'ana@x.com', password: 'segredo-longo-1' })
  })
  it('400 mostra a mensagem do servidor', async () => {
    mockFetch({
      'GET /api/setup/status': { open: true },
      'POST /api/setup': () => ({ status: 400, body: { error: 'a senha deve ter pelo menos 10 caracteres' } }),
    })
    wrap(ui, '/setup')
    await fill()
    expect(await screen.findByRole('alert')).toHaveTextContent('a senha deve ter pelo menos 10 caracteres')
  })
  it('oferece Já tenho conta, que abre o login sem voltar ao setup', async () => {
    mockFetch({ 'GET /api/setup/status': { open: true } })
    wrap(ui, '/setup')
    expect(await screen.findByRole('link', { name: 'Já tenho conta' })).toHaveAttribute('href', '/login?entrar=1')
  })
  it.each([
    [410, 'token de boot expirado; reinicie o serviço para gerar outro'],
    [429, 'muitas tentativas; tente de novo em alguns minutos'],
  ])('%i mostra a mensagem do servidor e mantém o formulário', async (status, error) => {
    mockFetch({ 'GET /api/setup/status': { open: true }, 'POST /api/setup': () => ({ status, body: { error } }) })
    wrap(ui, '/setup')
    await fill()
    expect(await screen.findByRole('alert')).toHaveTextContent(error)
    expect(screen.getByLabelText('Token de boot')).toBeInTheDocument()
  })
  it('status 404 mostra configuração já concluída com link ao login', async () => {
    mockFetch({ 'GET /api/setup/status': () => ({ status: 404, body: { error: 'setup já concluído' } }) })
    wrap(ui, '/setup')
    expect(await screen.findByText('Configuração inicial já concluída')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /login/i })).toHaveAttribute('href', '/login')
    expect(screen.queryByLabelText('Token de boot')).toBeNull()
  })
  it('erro de rede no status mostra o formulário', async () => {
    mockFetch({})
    vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('rede') }))
    wrap(ui, '/setup')
    expect(await screen.findByLabelText('Token de boot')).toBeInTheDocument()
  })
})
