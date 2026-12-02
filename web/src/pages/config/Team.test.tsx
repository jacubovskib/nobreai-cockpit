import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Team } from './Team'

function mock(team: unknown) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    if (url === '/api/team' && (init?.method ?? 'GET') === 'GET') return new Response(JSON.stringify(team), { status: 200 })
    if (url === '/api/projects') return new Response(JSON.stringify([{ id: 1, name: 'portal-api' }]), { status: 200 })
    if (url === '/api/team/share-cost' && init?.method === 'PUT') return new Response(null, { status: 204 })
    return new Response('{}', { status: 404 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><Team /></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

const off = { connected: false, revoked: false, url: '', member: null, last_contact: null, last_error: '', pending: 0, failing: 0, login: null }

describe('Team', () => {
  it('desconectado mostra o comando de login', async () => {
    mock({ status: off, links: null, share_cost: true })
    show()
    expect(await screen.findByText(/Não conectado\. No terminal:/)).toBeInTheDocument()
    expect(screen.getByText('nobre team login <url do servidor do time>')).toBeInTheDocument()
  })

  it('conectado mostra quem, contato, fila e projetos ligados', async () => {
    mock({
      status: { ...off, connected: true, url: 'https://time.exemplo', member: { id: 1, name: 'Ana', email: 'a@x' }, last_contact: new Date(Date.now() - 60000).toISOString(), pending: 3, failing: 1 },
      links: [{ project_id: 1, team_project_id: 7, team_project_name: 'Portal', repo_url: 'github.com/x/portal', linked_at: '' }],
      share_cost: true,
    })
    show()
    expect(await screen.findByText('Conectado como Ana em https://time.exemplo · último contato há 1 min')).toBeInTheDocument()
    expect(screen.getByText('3 cards esperando envio · 1 com erro')).toBeInTheDocument()
    expect(await screen.findByText('portal-api')).toBeInTheDocument()
    expect(screen.getByText('Portal')).toBeInTheDocument()
  })

  it('revogado pede novo login', async () => {
    mock({ status: { ...off, revoked: true, url: 'https://time.exemplo' }, links: [], share_cost: true })
    show()
    expect(await screen.findByText(/Dispositivo revogado\. Rode/)).toBeInTheDocument()
  })

  it('desligar o custo faz PUT com share false', async () => {
    const fn = mock({ status: off, links: [], share_cost: true })
    show()
    const box = await screen.findByRole('checkbox', { name: 'Compartilhar custo e tokens com o time' })
    expect(box).toBeChecked()
    expect(screen.getByText('Desligado, o time vê só a duração das sessões.')).toBeInTheDocument()
    fireEvent.click(box)
    await waitFor(() => {
      const c = fn.mock.calls.find(([u, i]) => u === '/api/team/share-cost' && i?.method === 'PUT')
      expect(JSON.parse(c![1]!.body!)).toEqual({ share: false })
    })
  })

  it('mostra os cards recusados pelo servidor do time', async () => {
    mock({ status: { ...off, connected: true, url: 'https://t', rejected: 2, rejected_reason: 'o card PRD-3 pertence a outro dispositivo' }, links: [], share_cost: true })
    show()
    expect(await screen.findByText('2 cards recusados pelo servidor do time: o card PRD-3 pertence a outro dispositivo')).toBeInTheDocument()
  })

  it('mostra o logout que ainda não chegou ao servidor do time', async () => {
    mock({ status: { ...off, pending_logout: true }, links: [], share_cost: true })
    show()
    expect(await screen.findByText('logout ainda não chegou ao servidor do time; tentando de novo')).toBeInTheDocument()
  })

  it('sem logout pendente não mostra o aviso', async () => {
    mock({ status: { ...off, connected: true, url: 'https://t' }, links: [], share_cost: true })
    show()
    expect(await screen.findByText(/Conectado como/)).toBeInTheDocument()
    expect(screen.queryByText(/logout ainda não chegou/)).not.toBeInTheDocument()
  })
})
