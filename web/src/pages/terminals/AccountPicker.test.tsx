import '@testing-library/jest-dom/vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AccountPicker } from './AccountPicker'

function stubFetch(options: Record<string, object>, postResp?: () => Response) {
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === 'POST' && url === '/api/account-switches') {
      return postResp ? postResp() : new Response(JSON.stringify({ session_id: 's1', state: 'running', manual: true }), { status: 202 })
    }
    if (url === '/api/account-options') {
      return new Response(JSON.stringify(options), { status: 200 })
    }
    return new Response('', { status: 204 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderPicker(terminalId: string, account: string | undefined, extra?: { agent?: string; cardKey?: string }) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <AccountPicker terminalId={terminalId} account={account} {...extra} />
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('AccountPicker', () => {
  it('sem opções mostra o texto da conta', async () => {
    stubFetch({})
    renderPicker('t1', 'bravonix')
    expect(await screen.findByText('Conta: bravonix')).toBeInTheDocument()
    expect(screen.queryByLabelText('Conta do terminal')).toBeNull()
  })

  it('lista as contas com uso e desabilita a sem login', async () => {
    stubFetch({
      t1: {
        session_id: 's1',
        current: 'bravonix',
        turn_open: false,
        options: [
          { name: 'nobretech', pct: 42.4, logged_in: true, over_limit: false },
          { name: 'pessoal', pct: 0, logged_in: false, over_limit: false },
        ],
      },
    })
    renderPicker('t1', 'bravonix')
    const select = await screen.findByLabelText('Conta do terminal')
    const optOk = screen.getByRole('option', { name: 'nobretech · 42%' }) as HTMLOptionElement
    const optNoLogin = screen.getByRole('option', { name: 'pessoal (sem login)' }) as HTMLOptionElement
    expect(select).toBeInTheDocument()
    expect(optOk.disabled).toBe(false)
    expect(optNoLogin.disabled).toBe(true)
  })

  it('confirma antes de pedir e envia terminal_id e to', async () => {
    const fn = stubFetch({
      t1: {
        session_id: 's1',
        current: 'bravonix',
        turn_open: false,
        options: [{ name: 'nobretech', pct: 42, logged_in: true, over_limit: false }],
      },
    })
    renderPicker('t1', 'bravonix')
    const select = await screen.findByLabelText('Conta do terminal')
    fireEvent.change(select, { target: { value: 'nobretech' } })

    expect(screen.getByText(/Trocar este terminal para a conta nobretech\?/)).toBeInTheDocument()
    expect(screen.getByText(/Comandos e subagentes em segundo plano deste terminal serão encerrados\./)).toBeInTheDocument()
    expect(fn.mock.calls.filter(([u, i]) => u === '/api/account-switches' && i?.method === 'POST')).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: 'Trocar' }))
    await waitFor(() => {
      const call = fn.mock.calls.find(([u, i]) => u === '/api/account-switches' && i?.method === 'POST')
      expect(call).toBeDefined()
      expect(JSON.parse(String(call![1]?.body))).toEqual({ terminal_id: 't1', to: 'nobretech' })
    })
  })

  it('avisa conta acima do limite e turno aberto', async () => {
    stubFetch(
      {
        t1: {
          session_id: 's1',
          current: 'bravonix',
          turn_open: true,
          options: [{ name: 'nobretech', pct: 95, logged_in: true, over_limit: true }],
        },
      },
      () => new Response(JSON.stringify({ error: 'a conversa deste terminal ainda não existe no disco' }), { status: 409 }),
    )
    renderPicker('t1', 'bravonix')
    const select = await screen.findByLabelText('Conta do terminal')
    fireEvent.change(select, { target: { value: 'nobretech' } })

    expect(screen.getByText(/A conta nobretech está em 95%\./)).toBeInTheDocument()
    expect(screen.getByText(/A troca acontece ao fim do turno\./)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Trocar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('a conversa deste terminal ainda não existe no disco')
  })

  it('troca para outro agente (Claude -> Antigravity) mostra aviso de nova conversa e envia to_agent', async () => {
    const fn = stubFetch({
      t1: {
        session_id: 's1',
        agent: 'claude',
        current: 'bravonix',
        turn_open: false,
        options: [
          { name: 'nobretech', agent: 'claude', account: 'nobretech', label: 'nobretech', pct: 20, has_pct: true, logged_in: true, over_limit: false, same_conversation: true },
          { name: 'agy', agent: 'agy', label: 'Antigravity', pct: 35, has_pct: true, logged_in: true, over_limit: false, same_conversation: false },
        ],
      },
    })
    renderPicker('t1', 'bravonix', { agent: 'claude', cardKey: 'NAC-193' })
    const select = await screen.findByLabelText('Conta do terminal')
    expect(screen.getByRole('option', { name: 'Antigravity · 35%' })).toBeInTheDocument()

    fireEvent.change(select, { target: { value: 'agy:' } })
    expect(screen.getByText(/Trocar este terminal para Antigravity\? O card NAC-193 será reaberto numa conversa nova/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Trocar' }))
    await waitFor(() => {
      const call = fn.mock.calls.find(([u, i]) => u === '/api/account-switches' && i?.method === 'POST')
      expect(call).toBeDefined()
      expect(JSON.parse(String(call![1]?.body))).toEqual({ terminal_id: 't1', to_agent: 'agy' })
    })
  })

  it('terminal Antigravity sem conta exibe seletor para trocar para Claude', async () => {
    const fn = stubFetch({
      t2: {
        session_id: 'agy:1',
        agent: 'agy',
        current: '',
        turn_open: false,
        options: [
          { name: 'bravonix', agent: 'claude', account: 'bravonix', label: 'Claude (bravonix)', pct: 10, has_pct: true, logged_in: true, over_limit: false, same_conversation: false },
        ],
      },
    })
    renderPicker('t2', undefined, { agent: 'agy' })
    const select = await screen.findByLabelText('Conta do terminal')
    expect(screen.getByRole('option', { name: 'Trocar agente…' })).toBeInTheDocument()

    fireEvent.change(select, { target: { value: 'claude:bravonix' } })
    fireEvent.click(screen.getByRole('button', { name: 'Trocar' }))
    await waitFor(() => {
      const call = fn.mock.calls.find(([u, i]) => u === '/api/account-switches' && i?.method === 'POST')
      expect(call).toBeDefined()
      expect(JSON.parse(String(call![1]?.body))).toEqual({ terminal_id: 't2', to_agent: 'claude', to: 'bravonix' })
    })
  })

  it('limpa confirmação ao mudar de terminalId', async () => {
    stubFetch({
      t1: {
        session_id: 's1', agent: 'claude', current: 'bravonix', turn_open: false,
        options: [{ name: 'agy', agent: 'agy', label: 'Antigravity', pct: 0, has_pct: false, logged_in: true, over_limit: false, same_conversation: false }],
      },
      t2: {
        session_id: 's2', agent: 'agy', current: '', turn_open: false,
        options: [{ name: 'bravonix', agent: 'claude', account: 'bravonix', label: 'Claude (bravonix)', pct: 10, has_pct: true, logged_in: true, over_limit: false, same_conversation: false }],
      },
    })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { rerender } = render(
      <QueryClientProvider client={qc}>
        <AccountPicker terminalId="t1" account="bravonix" agent="claude" />
      </QueryClientProvider>,
    )
    fireEvent.change(await screen.findByLabelText('Conta do terminal'), { target: { value: 'agy:' } })
    expect(screen.getByText(/Trocar este terminal para Antigravity\?/)).toBeInTheDocument()

    rerender(
      <QueryClientProvider client={qc}>
        <AccountPicker terminalId="t2" account={undefined} agent="agy" />
      </QueryClientProvider>,
    )
    expect(screen.queryByText(/Trocar este terminal para Antigravity\?/)).toBeNull()
    expect(await screen.findByLabelText('Conta do terminal')).toBeInTheDocument()
  })

  it('em terminal Codex sem session_id permite trocar para Antigravity', async () => {
    const fn = stubFetch({
      t3: {
        session_id: '',
        agent: 'codex',
        current: '',
        turn_open: false,
        options: [
          { name: 'agy', agent: 'agy', label: 'Antigravity', pct: 0, has_pct: false, logged_in: true, over_limit: false, same_conversation: false },
          { name: 'bravonix', agent: 'claude', account: 'bravonix', label: 'Claude (bravonix)', pct: 15, has_pct: true, logged_in: true, over_limit: false, same_conversation: false },
        ],
      },
    })
    renderPicker('t3', undefined, { agent: 'codex' })
    const select = await screen.findByLabelText('Conta do terminal')
    expect(screen.getByRole('option', { name: 'Trocar agente…' })).toBeInTheDocument()
    fireEvent.change(select, { target: { value: 'agy:' } })
    expect(screen.getByText(/Trocar este terminal para Antigravity\?/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Trocar' }))
    await waitFor(() => {
      const call = fn.mock.calls.find(([u, i]) => u === '/api/account-switches' && i?.method === 'POST')
      expect(call).toBeDefined()
      expect(JSON.parse(String(call![1]?.body))).toEqual({ terminal_id: 't3', to_agent: 'agy' })
    })
  })
})
