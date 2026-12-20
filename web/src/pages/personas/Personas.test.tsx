import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TeamRoom, Preview } from './Personas'

afterEach(() => vi.unstubAllGlobals())

it('mantém o rascunho em conflito e isola projetos', async () => {
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init: RequestInit) =>
    init.method === 'GET' ? new Response('[]') : new Response('{"error":"Conflito"}', { status: 409 })))
  const client = new QueryClient()
  const room = (id: number) => <QueryClientProvider client={client}><TeamRoom key={id} project={id} /></QueryClientProvider>
  const view = render(room(1))
  fireEvent.click(await screen.findByText('Criar persona'))
  fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'Maia' } })
  fireEvent.click(screen.getByText('Salvar versão'))
  expect(await screen.findByRole('alert')).toHaveTextContent('Conflito')
  expect(screen.getByDisplayValue('Maia')).toBeInTheDocument()
  view.rerender(room(2))
  expect(screen.queryByDisplayValue('Maia')).toBeNull()
})

it('mostra custo desconhecido e invalida a simulação ao mudar escopo', async () => {
  const fetch = vi.fn(async (url: string) => url.endsWith('/runs') ? new Response('null') : new Response(JSON.stringify({ hash: 'abc', steps: [{ id: 'qa', name: 'Nina', title: 'Testes', provider: 'codex' }] })))
  vi.stubGlobal('fetch', fetch)
  render(<QueryClientProvider client={new QueryClient()}><Preview card="X-1" project={1}/></QueryClientProvider>)
  fireEvent.click(screen.getByText('Simular'))
  expect(await screen.findByText(/Custo desconhecido/)).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('Escopo'), { target: { value: 'back' } })
  await waitFor(() => expect(screen.queryByText(/Custo desconhecido/)).toBeNull())
  expect(fetch.mock.calls.filter(([url]) => url.endsWith('/plans'))).toHaveLength(1)
})

it('exige autorização para a API alternativa e a revoga ao mudar o modelo', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('[]')))
  render(<QueryClientProvider client={new QueryClient()}><TeamRoom project={1} /></QueryClientProvider>)
  fireEvent.click(await screen.findByText('Criar persona'))
  fireEvent.click(screen.getByText('Adicionar alternativa'))
  fireEvent.change(screen.getAllByRole('combobox', { name: 'Modalidade' })[1], { target: { value: 'api' } })
  const consent = screen.getByRole('checkbox', { name: /Autorizar troca automática/ })
  expect(consent).not.toBeChecked()
  fireEvent.click(consent)
  expect(consent).toBeChecked()
  fireEvent.change(screen.getAllByLabelText('Modelo')[1], { target: { value: 'modelo-2' } })
  expect(consent).not.toBeChecked()
  fireEvent.click(consent)
  fireEvent.change(screen.getAllByLabelText('Conta (0 = padrão)')[1], { target: { value: '7' } })
  expect(consent).not.toBeChecked()
  fireEvent.click(screen.getByText('Subir prioridade'))
  expect(screen.queryByRole('checkbox', { name: /Autorizar troca automática/ })).toBeNull()
})
