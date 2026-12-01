import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { ResetPassword } from './ResetPassword'
import { mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const ui = <Routes><Route path="/redefinir/:token" element={<ResetPassword />} /><Route path="/" element={<p>board</p>} /></Routes>
const bodies = (f: ReturnType<typeof mockFetch>, method: string) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === method).map((c) => JSON.parse((c[1] as RequestInit).body as string))

async function send(pw: string) {
  await userEvent.type(await screen.findByLabelText('Nova senha'), pw)
  await userEvent.click(screen.getByRole('button', { name: 'Redefinir senha' }))
}

describe('ResetPassword', () => {
  it('mostra o e-mail e o erro de senha fraca do servidor', async () => {
    mockFetch({
      'GET /api/resets/tok': { email: 'bia@x.com', name: 'Bia' },
      'POST /api/resets/tok': () => ({ status: 400, body: { error: 'a senha precisa de ao menos 10 caracteres' } }),
    })
    wrap(ui, '/redefinir/tok')
    expect(await screen.findByText('bia@x.com')).toBeInTheDocument()
    await send('curta')
    expect(await screen.findByRole('alert')).toHaveTextContent('a senha precisa de ao menos 10 caracteres')
  })
  it('sucesso manda a senha e vai para o board', async () => {
    const f = mockFetch({
      'GET /api/resets/tok': { email: 'bia@x.com', name: 'Bia' },
      'POST /api/resets/tok': { id: 3 },
    })
    wrap(ui, '/redefinir/tok')
    await send('senha-nova-boa')
    await waitFor(() => expect(screen.getByText('board')).toBeInTheDocument())
    expect(bodies(f, 'POST')).toEqual([{ password: 'senha-nova-boa' }])
  })
  it('link usado ou vencido mostra o erro e não mostra o formulário', async () => {
    mockFetch({ 'GET /api/resets/tok': () => ({ status: 410, body: { error: 'link expirado' } }) })
    wrap(ui, '/redefinir/tok')
    expect(await screen.findByRole('alert')).toHaveTextContent('link expirado')
    expect(screen.queryByLabelText('Nova senha')).toBeNull()
  })
})
