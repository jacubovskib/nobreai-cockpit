import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { AcceptInvite } from './AcceptInvite'
import { mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const ui = <Routes><Route path="/convite/:token" element={<AcceptInvite />} /><Route path="/" element={<p>board</p>} /></Routes>

async function fill() {
  await userEvent.type(await screen.findByLabelText('Nome'), 'Bia')
  await userEvent.type(screen.getByLabelText('Senha'), 'curta')
  await userEvent.click(screen.getByRole('button', { name: 'Criar conta' }))
}

describe('AcceptInvite', () => {
  it('mostra o e-mail do convite e erro de senha curta', async () => {
    mockFetch({
      'GET /api/invites/tok': { email: 'bia@x.com', role: 'membro' },
      'POST /api/invites/tok/accept': () => ({ status: 400, body: { error: 'a senha deve ter pelo menos 10 caracteres' } }),
    })
    wrap(ui, '/convite/tok')
    expect(await screen.findByText('bia@x.com')).toBeInTheDocument()
    await fill()
    expect(await screen.findByRole('alert')).toHaveTextContent('a senha deve ter pelo menos 10 caracteres')
  })
  it('sucesso navega para /', async () => {
    mockFetch({
      'GET /api/invites/tok': { email: 'bia@x.com', role: 'membro' },
      'POST /api/invites/tok/accept': { id: 3 },
    })
    wrap(ui, '/convite/tok')
    await fill()
    await waitFor(() => expect(screen.getByText('board')).toBeInTheDocument())
  })
  it('convite inválido mostra o erro', async () => {
    mockFetch({ 'GET /api/invites/tok': () => ({ status: 404, body: { error: 'convite inválido ou já usado' } }) })
    wrap(ui, '/convite/tok')
    expect(await screen.findByRole('alert')).toHaveTextContent('convite inválido ou já usado')
  })
})
