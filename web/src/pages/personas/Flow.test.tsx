import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Flow } from './Flow'

afterEach(() => vi.unstubAllGlobals())

it('vincula a decisão à entrega e não persiste a chave no cache ou no corpo', async () => {
  const client = new QueryClient()
  const state = { id: 17, state: 'waiting', digest: 'abc', version: 5, index: 0, pending: ['Tecnologia'],
    plan: { steps: [{ id: 'arch', title: 'Contrato' }] }, spent: 50, reserved: 0, budget: 100, history: [] }
  const secret = 'x'.repeat(32)
  const send = vi.fn(async (_path: string, init: RequestInit) => init.method === 'POST'
    ? new Response('{"error":"Decisão antiga"}', { status: 409 }) : new Response(JSON.stringify(state)))
  vi.stubGlobal('fetch', send)
  render(<QueryClientProvider client={client}><Flow card="A-1" onStart={() => {}} /></QueryClientProvider>)
  fireEvent.change(await screen.findByLabelText('Chave pessoal de autorização'), { target: { value: secret } })
  fireEvent.click(screen.getByText('Aprovar'))
  expect(await screen.findByRole('alert')).toHaveTextContent('Decisão antiga')
  const request = send.mock.calls.find(([url]) => url === '/api/runs/17/decisions')![1]
  expect(JSON.parse(String(request.body))).toMatchObject({ version: 5, action: 'approve', digest: 'abc' })
  expect(String(request.body)).not.toContain(secret)
  expect(JSON.stringify(client.getQueriesData({}))).not.toContain(secret)
  await waitFor(() => expect(screen.getByLabelText('Chave pessoal de autorização')).toHaveValue(''))
})

it('distingue a falha antiga da versão corrigida nos resultados do QA', async () => {
  const state = { id: 3, version: 8, index: 0, state: 'completed', plan: { steps: [] },
    budget: 100, spent: 50, reserved: 0, tree: 'nova', history: [], evidence: [
      { file: 'test.py', started: '2026-12-18T10:00:00Z', target: 'back', tree: 'antiga', exit: 1, millis: 95 },
      { file: 'test.py', started: '2026-12-18T10:01:00Z', target: 'back', tree: 'nova', exit: 0, millis: 85 },
    ] }
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(state))))
  render(<QueryClientProvider client={new QueryClient()}><Flow card="A-2" onStart={() => {}} /></QueryClientProvider>)
  expect(await screen.findByText('Falhou')).toBeInTheDocument()
  expect(screen.getByText('Passou')).toBeInTheDocument()
  expect(screen.getByText('Versão anterior')).toBeInTheDocument()
})
