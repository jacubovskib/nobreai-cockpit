import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TerminalFocusLayout, type FocusItem } from './TerminalFocusLayout'

const item1: FocusItem = {
  t: {
    id: 't1',
    card_key: 'NAC-10',
    agent: 'claude',
    origin: 'plataforma',
    title: 'Login OAuth',
    dir: '/w/api',
    pid: 123,
    started_at: '2026-12-06T10:00:00Z',
    ended_at: null,
    exit_code: null,
    cols: 120,
    rows: 36,
    clients: 1,
  },
  project: { id: 1, name: 'api', path: '/w/api', capture: true, base_branch: 'main', parent_id: null, kind: 'repo' },
  cardKey: 'NAC-10',
  sessionId: 'claude:s1',
  ctxPct: 42,
  whereStopped: '',
}

const item2: FocusItem = {
  ...item1,
  t: { ...item1.t, id: 't2', card_key: 'NAC-11', title: 'Refatorar fila', agent: 'codex' },
  cardKey: 'NAC-11',
  sessionId: 'codex:s2',
}

afterEach(() => vi.unstubAllGlobals())

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('TerminalFocusLayout', () => {
  it('renderiza mensagens de chat com Markdown, tool calls colapsáveis, troca modelo/esforço ao vivo e envia atalho Aprovar (y)', async () => {
    const posts: Array<{ url: string; body: unknown }> = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if ((url === '/api/terminals/t1/key' || url === '/api/terminals/t1/input') && init?.method === 'POST') {
        posts.push({ url, body: JSON.parse(String(init.body)) })
        return new Response(null, { status: 204 })
      }
      if (url.startsWith('/api/terminals/t1/messages')) {
        return new Response(JSON.stringify({
          terminal_id: 't1',
          session_id: 'claude:s1',
          source: 'transcript',
          agent: 'claude',
          messages: [
            { id: 'u1', role: 'user', text: 'Corrija o bug', at: '2026-12-06T10:00:00Z' },
            {
              id: 'a1',
              role: 'assistant',
              text: 'Vou ler o arquivo **auth.go**.',
              tools: [{ name: 'Read', summary: 'auth.go', input: '{"file_path":"auth.go"}' }],
              at: '2026-12-06T10:00:05Z',
            },
          ],
        }), { status: 200 })
      }
      if (url === '/api/prompts') return new Response('[]', { status: 200 })
      return new Response('{}', { status: 404 })
    }))

    const onSelect = vi.fn()
    const onCreateCheapest = vi.fn()
    wrap(
      <TerminalFocusLayout
        items={[item1, item2]}
        activeId="t1"
        projects={[item1.project!]}
        ctxLimit={80}
        onSelect={onSelect}
        onCreateNew={vi.fn()}
        onCreateCheapest={onCreateCheapest}
        onOpenPanel={vi.fn()}
      />,
    )

    expect(await screen.findByText('Corrija o bug')).toBeInTheDocument()
    expect(screen.getAllByText('auth.go').length).toBeGreaterThanOrEqual(2)
    expect(screen.getByText('Read')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Aprovar (y)' }))
    fireEvent.change(screen.getByLabelText('Trocar modelo'), { target: { value: 'cheapest' } })
    fireEvent.change(screen.getByLabelText('Trocar esforço'), { target: { value: 'low' } })
    await waitFor(() => expect(posts).toHaveLength(3))
    expect(posts).toEqual([
      { url: '/api/terminals/t1/key', body: { key: 'yes' } },
      { url: '/api/terminals/t1/input', body: { text: '/model haiku' } },
      { url: '/api/terminals/t1/input', body: { text: '/effort low' } },
    ])

    fireEvent.click(screen.getByRole('button', { name: '+ Econômico' }))
    expect(onCreateCheapest).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByRole('button', { name: /Refatorar fila/ }))
    expect(onSelect).toHaveBeenCalledWith('t2')
  })

  it('mostra a conta do Claude do terminal no cabeçalho, só quando ele tem conta', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })))
    const focus = (it: FocusItem) => (
      <TerminalFocusLayout
        items={[it]}
        activeId="t1"
        projects={[it.project!]}
        ctxLimit={80}
        onSelect={vi.fn()}
        onCreateNew={vi.fn()}
        onCreateCheapest={vi.fn()}
        onOpenPanel={vi.fn()}
      />
    )
    const { unmount } = wrap(focus({ ...item1, t: { ...item1.t, account: 'nobretech' } }))
    expect(await screen.findByText('Conta: nobretech')).toBeInTheDocument()
    unmount()
    wrap(focus(item1))
    expect((await screen.findAllByText('Login OAuth')).length).toBeGreaterThan(0)
    expect(screen.queryByText(/^Conta: /)).toBeNull()
  })
})
