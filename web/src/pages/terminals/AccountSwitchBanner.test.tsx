import '@testing-library/jest-dom/vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AccountSwitchBanner } from './AccountSwitchBanner'

const sw = (o: object = {}) => ({
  session_id: 's1', card_key: 'NAC-162', from: 'bravonix', to: 'nobretech', window: 'five_hour', pct: 91.2, platform: true,
  state: 'pending', forced: false, old_terminal_id: 't1', new_terminal_id: '', error: '', created_at: '2026-12-07T10:00:00Z', ...o,
})

function api(list: object[], extra: Record<string, () => Response> = {}) {
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const k = `${init?.method ?? 'GET'} ${url}`
    if (extra[k]) return extra[k]()
    if (url === '/api/account-switches') return new Response(JSON.stringify(list), { status: 200 })
    return new Response('', { status: 204 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const Where = () => <output data-testid="where">{useLocation().pathname + useLocation().search}</output>
function renderBanner(props: { sessionId?: string; cardKey?: string }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter><AccountSwitchBanner {...props} /><Where /></MemoryRouter></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

describe('AccountSwitchBanner', () => {
  it('plataforma pendente: texto e Cancelar troca', async () => {
    const fn = api([sw()])
    renderBanner({ sessionId: 's1' })
    expect(await screen.findByText('Conta bravonix em 91% do limite de 5h. Ao fim do turno, NAC-162 reabre na conta nobretech.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar troca' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/cancel', expect.objectContaining({ method: 'POST' })))
  })

  it('janela semanal diz "limite semanal"', async () => {
    api([sw({ window: 'seven_day', pct: 96 })])
    renderBanner({ sessionId: 's1' })
    expect(await screen.findByText(/em 96% do limite semanal\./)).toBeInTheDocument()
  })

  it('sistema: Reabrir na plataforma e segue para o terminal novo', async () => {
    const fn = api([sw({ platform: false })], { 'POST /api/account-switches/s1/reopen': () => new Response(JSON.stringify({ terminal_id: 'tn' }), { status: 200 }) })
    renderBanner({ cardKey: 'NAC-162' })
    expect(await screen.findByText('Conta bravonix em 91% do limite de 5h. Reabra NAC-162 na plataforma para seguir na conta nobretech.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Reabrir na plataforma' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/reopen', expect.objectContaining({ method: 'POST' })))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/terminals?id=tn'))
  })

  it('forçada: sem botão de cancelar', async () => {
    api([sw({ forced: true })])
    renderBanner({ sessionId: 's1' })
    expect(await screen.findByText('Limite da conta bravonix esgotado: reabrindo NAC-162 na conta nobretech.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Cancelar troca' })).toBeNull()
  })

  it('em andamento e com falha', async () => {
    api([sw({ state: 'running' })])
    const a = renderBanner({ sessionId: 's1' })
    expect(await screen.findByText('Trocando de conta e reabrindo NAC-162…')).toBeInTheDocument()
    a.unmount()
    api([sw({ state: 'failed', error: 'sem terminal livre' })])
    renderBanner({ sessionId: 's1' })
    expect(await screen.findByText('sem terminal livre')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Continuar no card' })).toHaveAttribute('href', '/cards/NAC-162')
  })

  it('cancelada, concluída ou de outro card: nada; vale a troca mais recente', async () => {
    api([sw({ state: 'cancelled' }), sw({ session_id: 's2', card_key: 'NAC-9' })])
    const a = renderBanner({ cardKey: 'NAC-162' })
    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalled())
    expect(a.container.querySelector('[role=status]')).toBeNull()
    a.unmount()
    api([sw({ state: 'done', created_at: '2026-12-07T11:00:00Z' }), sw({ created_at: '2026-12-07T09:00:00Z' })])
    const b = renderBanner({ cardKey: 'NAC-162' })
    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 20))
    expect(b.container.querySelector('[role=status]')).toBeNull()
  })

  it('reabrir navega mesmo que a lista passe a done e o banner desmonte antes da resposta', async () => {
    let done = false
    const fn = vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') { done = true; await new Promise((r) => setTimeout(r, 30)); return new Response(JSON.stringify({ terminal_id: 'tn' }), { status: 200 }) }
      return new Response(JSON.stringify([sw({ platform: false, state: done ? 'done' : 'pending' })]), { status: 200 })
    })
    vi.stubGlobal('fetch', fn)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter><AccountSwitchBanner sessionId="s1" /><Where /></MemoryRouter></QueryClientProvider>)
    fireEvent.click(await screen.findByRole('button', { name: 'Reabrir na plataforma' }))
    await qc.invalidateQueries({ queryKey: ['account-switches'] })
    await waitFor(() => expect(screen.queryByLabelText('Troca de conta')).toBeNull())
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/terminals?id=tn'))
  })
})
