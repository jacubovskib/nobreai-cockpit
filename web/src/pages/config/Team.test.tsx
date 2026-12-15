import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Team } from './Team'

const defaultProjects = [
  { id: 1, name: 'portal-api', path: '/repo/portal-api', parent_id: null, kind: 'repo' },
  { id: 2, name: 'checkout-web', path: '/repo/checkout-web', parent_id: null, kind: 'repo' },
]

function mock(team: unknown, extra?: (url: string, init?: { method?: string; body?: string }) => Response | null) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const custom = extra?.(url, init)
    if (custom) return custom
    if (url === '/api/team' && (init?.method ?? 'GET') === 'GET') return new Response(JSON.stringify(team), { status: 200 })
    if (url === '/api/projects') return new Response(JSON.stringify(defaultProjects), { status: 200 })
    if (url === '/api/team/share-cost' && init?.method === 'PUT') return new Response(null, { status: 204 })
    if (url === '/api/team/logout' && init?.method === 'POST') return new Response(null, { status: 204 })
    if (url === '/api/team/unlink' && init?.method === 'POST') return new Response(null, { status: 204 })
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
  it('desconectado mostra o comando de login e o formulário para conectar', async () => {
    mock({ status: off, links: null, share_cost: true })
    show()
    expect(await screen.findByText(/Não conectado\./)).toBeInTheDocument()
    expect(screen.getByText('nobre team login <url do servidor do time>')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Conectar' })).toBeInTheDocument()
  })

  it('inicia login pela UI, mostra o código e o link de aprovação', async () => {
    const fn = mock({ status: off, links: [], share_cost: true }, (url, init) => {
      if (url === '/api/team/login' && init?.method === 'POST') {
        return new Response(JSON.stringify({
          user_code: 'ABCD-1234',
          verify_url: 'http://127.0.0.1:7430/dispositivo?code=ABCD-1234',
          state: 'pendente',
          expires_at: new Date(Date.now() + 600_000).toISOString(),
        }), { status: 200 })
      }
      return null
    })
    show()
    const input = await screen.findByRole('textbox', { name: 'URL do servidor do time' })
    fireEvent.change(input, { target: { value: 'http://127.0.0.1:7430' } })
    fireEvent.click(screen.getByRole('button', { name: 'Conectar' }))
    expect(await screen.findByText('ABCD-1234')).toBeInTheDocument()
    const link = screen.getByRole('link', { name: 'Abrir no navegador para aprovar' })
    expect(link).toHaveAttribute('href', 'http://127.0.0.1:7430/dispositivo?code=ABCD-1234')
    const call = fn.mock.calls.find(([u, i]) => u === '/api/team/login' && i?.method === 'POST')
    expect(JSON.parse(call![1]!.body!)).toEqual({ url: 'http://127.0.0.1:7430' })
  })

  it('conectado mostra quem, contato, fila, projetos ligados e permite desconectar', async () => {
    const fn = mock({
      status: { ...off, connected: true, url: 'https://time.exemplo', member: { id: 1, name: 'Ana', email: 'a@x' }, last_contact: new Date(Date.now() - 60000).toISOString(), pending: 3, failing: 1 },
      links: [{ project_id: 1, team_project_id: 7, team_project_name: 'Portal', repo_url: 'github.com/x/portal', linked_at: '' }],
      share_cost: true,
    })
    show()
    expect(await screen.findByText('Conectado como Ana em https://time.exemplo · último contato há 1 min')).toBeInTheDocument()
    expect(screen.getByText('3 cards esperando envio · 1 com erro')).toBeInTheDocument()
    expect(await screen.findByText('portal-api')).toBeInTheDocument()
    expect(screen.getByText('Portal')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Desconectar' }))
    await waitFor(() => {
      expect(fn.mock.calls.some(([u, i]) => u === '/api/team/logout' && i?.method === 'POST')).toBe(true)
    })
  })

  it('liga e desliga projetos pela UI com prévia de cards abertos', async () => {
    const fn = mock({
      status: { ...off, connected: true, url: 'https://time.exemplo', member: { id: 1, name: 'Ana', email: 'a@x' } },
      links: [{ project_id: 1, team_project_id: 7, team_project_name: 'Portal', repo_url: 'github.com/x/portal', linked_at: '' }],
      share_cost: true,
    }, (url, init) => {
      if (url === '/api/team/link' && init?.method === 'POST') {
        const body = JSON.parse(init.body ?? '{}') as { confirm?: boolean }
        if (!body.confirm) {
          return new Response(JSON.stringify({
            project_name: 'checkout-web',
            team_project: { id: 9, name: 'Checkout' },
            open_cards: 4,
          }), { status: 200 })
        }
        return new Response(JSON.stringify({ queued: 4 }), { status: 200 })
      }
      return null
    })
    show()
    // Desligar projeto ligado.
    fireEvent.click(await screen.findByRole('button', { name: 'Desligar portal-api' }))
    await waitFor(() => {
      const c = fn.mock.calls.find(([u, i]) => u === '/api/team/unlink' && i?.method === 'POST')
      expect(JSON.parse(c![1]!.body!)).toEqual({ path: '/repo/portal-api' })
    })

    // Ligar projeto ainda desligado.
    fireEvent.click(screen.getByRole('button', { name: 'Ligar ao time' }))
    expect(await screen.findByText(/Enviar os 4 cards abertos agora/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar vínculo' }))
    expect(await screen.findByText('Projeto ligado a Checkout (4 cards entraram na fila).')).toBeInTheDocument()
    const confirmCall = fn.mock.calls.filter(([u, i]) => u === '/api/team/link' && i?.method === 'POST')[1]
    expect(JSON.parse(confirmCall[1]!.body!)).toEqual({ path: '/repo/checkout-web', confirm: true, upload_open: true })
  })

  it('revogado pede novo login', async () => {
    mock({ status: { ...off, revoked: true, url: 'https://time.exemplo' }, links: [], share_cost: true })
    show()
    expect(await screen.findByText(/Dispositivo revogado\./)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Conectar' })).toBeInTheDocument()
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
