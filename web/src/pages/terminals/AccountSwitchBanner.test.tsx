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
function renderBanner(props: { sessionId?: string; cardKey?: string; terminalId?: string; simple?: boolean }) {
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

  it('recusada dispensada (cancelada da plataforma, com o motivo antigo): nada', async () => {
    api([sw({ state: 'cancelled', error: 'sem terminal livre', old_terminal_id: '' })])
    const r = renderBanner({ sessionId: 's1' })
    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalled())
    await new Promise((res) => setTimeout(res, 20))
    expect(r.container.querySelector('[role=status]')).toBeNull()
  })

  it('recusada (plataforma): motivo, Tentar de novo sem navegar e Dispensar', async () => {
    const fn = api([sw({ state: 'refused', error: 'nenhuma outra conta logada', old_terminal_id: '' })])
    renderBanner({ sessionId: 's1' })
    expect(await screen.findByText('Troca de conta recusada: nenhuma outra conta logada')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Cancelar troca' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/retry', expect.objectContaining({ method: 'POST' })))
    fireEvent.click(screen.getByRole('button', { name: 'Dispensar' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/dismiss', expect.objectContaining({ method: 'POST' })))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/$/)
  })

  it('recusada (sistema): Tentar de novo segue para o terminal novo', async () => {
    const fn = api([sw({ state: 'refused', platform: false, error: 'sem terminal livre' })], {
      'POST /api/account-switches/s1/retry': () => new Response(JSON.stringify({ terminal_id: 'tn' }), { status: 200 }),
    })
    renderBanner({ cardKey: 'NAC-162' })
    expect(await screen.findByText('Troca de conta recusada: sem terminal livre')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Reabrir na plataforma' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Tentar de novo' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/retry', expect.objectContaining({ method: 'POST' })))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/terminals?id=tn'))
  })

  it('recusada de novo: o motivo novo aparece uma vez e os botões voltam', async () => {
    let refusedAgain = false
    const fn = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST' && url === '/api/account-switches/s1/retry') {
        refusedAgain = true
        return new Response(JSON.stringify({ error: 'nenhuma outra conta logada' }), { status: 409 })
      }
      return new Response(JSON.stringify([sw({ state: 'refused', platform: false, error: refusedAgain ? 'nenhuma outra conta logada' : 'sem terminal livre' })]), { status: 200 })
    })
    vi.stubGlobal('fetch', fn)
    renderBanner({ sessionId: 's1' })
    fireEvent.click(await screen.findByRole('button', { name: 'Tentar de novo' }))
    expect(await screen.findByText('Troca de conta recusada: nenhuma outra conta logada')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Tentar de novo' })).toBeEnabled())
    expect(screen.getByRole('button', { name: 'Dispensar' })).toBeEnabled()
  })

  it('recusada: o 409 da ação aparece ao lado dos botões', async () => {
    api([sw({ state: 'refused', error: 'sem terminal livre' })], {
      'POST /api/account-switches/s1/dismiss': () => new Response(JSON.stringify({ error: 'a troca já começou' }), { status: 409 }),
    })
    renderBanner({ sessionId: 's1' })
    fireEvent.click(await screen.findByRole('button', { name: 'Dispensar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('a troca já começou')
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

  it('manual pendente em terminal sem card: texto e Cancelar troca', async () => {
    const fn = api([sw({ card_key: '', manual: true, terminal_id: 't1', old_terminal_id: '' })])
    renderBanner({ terminalId: 't1', simple: true })
    expect(await screen.findByText('Ao fim do turno, este terminal passa para a conta nobretech.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar troca' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/cancel', expect.objectContaining({ method: 'POST' })))
  })

  it('done com notice mostra o aviso e Dispensar', async () => {
    const fn = api([sw({ state: 'done', terminal_id: 'tn', notice: 'A retomada não abriu: a conversa nova na conta nobretech não leva o histórico.' })])
    renderBanner({ terminalId: 'tn', simple: true })
    expect(await screen.findByText('A retomada não abriu: a conversa nova na conta nobretech não leva o histórico.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Dispensar' }))
    await waitFor(() => expect(fn).toHaveBeenCalledWith('/api/account-switches/s1/dismiss', expect.objectContaining({ method: 'POST' })))
  })

  it('com terminalId não vaza troca de outro terminal do mesmo card', async () => {
    api([sw({ session_id: 's-antiga', card_key: 'NAC-162', terminal_id: 't-antigo', old_terminal_id: 't-antigo', state: 'failed', error: 'falha antiga' })])
    const r = renderBanner({ terminalId: 't-novo', cardKey: 'NAC-162' })
    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalled())
    await new Promise((res) => setTimeout(res, 20))
    expect(r.container.querySelector('[role=status]')).toBeNull()
  })

  it('troca manual de agente mostra o nome do agente destino', async () => {
    api([sw({ manual: true, from_agent: 'claude', to_agent: 'agy', to: '', terminal_id: 't1', old_terminal_id: '' })])
    const r = renderBanner({ terminalId: 't1', simple: true })
    expect(await screen.findByText('Ao fim do turno, este terminal passa para Antigravity.')).toBeInTheDocument()
    r.unmount()

    api([sw({ manual: true, state: 'running', from_agent: 'agy', to_agent: 'claude', to: 'nobretech', terminal_id: 't2', old_terminal_id: 't2' })])
    const r2 = renderBanner({ terminalId: 't2', simple: true })
    expect(await screen.findByText('Trocando para Claude (nobretech)…')).toBeInTheDocument()
    r2.unmount()

    api([sw({ manual: true, state: 'running', from_agent: 'agy', to_agent: 'codex', to: '', terminal_id: 't3', old_terminal_id: 't3' })])
    renderBanner({ terminalId: 't3', simple: true })
    expect(await screen.findByText('Trocando para Codex…')).toBeInTheDocument()
  })
})
