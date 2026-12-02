import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { Device } from './Device'
import { mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const ui = <Routes><Route path="/dispositivo" element={<Device />} /></Routes>

describe('Device', () => {
  it('mostra o nome do dispositivo e o código', async () => {
    mockFetch({ 'GET /api/device/code/ABCD-1234': { name: 'notebook-ana' } })
    wrap(ui, '/dispositivo?codigo=ABCD-1234')
    expect(await screen.findByText('notebook-ana')).toBeInTheDocument()
    expect(screen.getByText(/Ligar o Cockpit de/)).toHaveTextContent('Ligar o Cockpit de notebook-ana à sua conta?')
    expect(screen.getByText('ABCD-1234')).toBeInTheDocument()
    expect(screen.getByText(/Só confirme se você acabou de rodar/)).toHaveTextContent(
      'Só confirme se você acabou de rodar nobre team login e o código bate com o do terminal.')
  })
  it('ligar envia o código e mostra o aviso final', async () => {
    const f = mockFetch({
      'GET /api/device/code/ABCD-1234': { name: 'notebook-ana' },
      'POST /api/device/approve': () => ({ status: 204 }),
    })
    wrap(ui, '/dispositivo?codigo=ABCD-1234')
    await userEvent.click(await screen.findByRole('button', { name: 'Ligar' }))
    expect(await screen.findByText('Pronto. Pode voltar ao terminal.')).toBeInTheDocument()
    const post = f.mock.calls.find((c) => (c[1] as RequestInit | undefined)?.method === 'POST')!
    expect(JSON.parse((post[1] as RequestInit).body as string)).toEqual({ user_code: 'ABCD-1234' })
  })
  it('código vencido mostra o texto', async () => {
    mockFetch({ 'GET /api/device/code/OLD': () => ({ status: 404, body: { error: 'código vencido ou inválido' } }) })
    wrap(ui, '/dispositivo?codigo=OLD')
    expect(await screen.findByText(/Este código venceu\. Rode/)).toHaveTextContent('Rode nobre team login de novo.')
    expect(screen.queryByRole('button', { name: 'Ligar' })).toBeNull()
  })
  it('sem código na URL pede para rodar o comando', async () => {
    mockFetch({})
    wrap(ui, '/dispositivo')
    await waitFor(() => expect(screen.getByText(/Este código venceu/)).toBeInTheDocument())
  })
})
