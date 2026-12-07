import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AppRoutes } from './routes'
import { COMPANY_STORAGE_KEY } from './project'

const companies = [
  { id: 1, name: 'Pessoal', color: '', allowed_providers: [], claude_accounts: [], claude_account: '', created_at: '2026-12-04T00:00:00Z' },
  { id: 2, name: 'Bravonix', color: '#3987E5', allowed_providers: ['claude', 'kiro'], claude_accounts: ['empresa'], claude_account: 'empresa', created_at: '2026-12-04T00:00:00Z' },
]
const projects = [
  { id: 1, name: 'cockpit', path: '/w/cockpit', capture: true, base_branch: 'main', parent_id: null, company_id: 1, kind: 'repo' },
  { id: 2, name: 'turing', path: '/w/turing', capture: true, base_branch: 'main', parent_id: null, company_id: 2, kind: 'repo' },
]

function mockApi(extra: Record<string, unknown> = {}) {
  const routes: Record<string, unknown> = {
    '/api/health': { ok: true, version: 'v0.1.0' },
    '/api/settings': { demo: false, currency: 'USD', brl_rate: 5 },
    '/api/companies': companies,
    '/api/projects': projects,
    '/api/cards': [
      { id: 10, key: 'NAC-1', title: 'Card Pessoal', project_id: 1, column: 'backlog', type: 'tarefa', labels: [], priority: 'media', created_at: '2026-12-04T00:00:00Z', updated_at: '2026-12-04T00:00:00Z', signal: '', blocked_by: '', readiness: { met: 0, total: 0, ready: false, checks: [] }, totals: { input: 0, output: 0, cache_write: 0, cache_read: 0, cost_usd: 0, credits: 0, unpriced: false }, open_questions: 0, open_todos: 0, total_todos: 0 },
      { id: 11, key: 'NAC-2', title: 'Card Bravonix', project_id: 2, column: 'backlog', type: 'tarefa', labels: [], priority: 'media', created_at: '2026-12-04T00:00:00Z', updated_at: '2026-12-04T00:00:00Z', signal: '', blocked_by: '', readiness: { met: 0, total: 0, ready: false, checks: [] }, totals: { input: 0, output: 0, cache_write: 0, cache_read: 0, cost_usd: 0, credits: 0, unpriced: false }, open_questions: 0, open_todos: 0, total_todos: 0 },
    ],
    '/api/usage/totals?group=project': [],
    '/api/sessions?limit=200': [],
    '/api/terminals': [],
    '/api/context/live': [],
    ...extra,
  }
  const fn = vi.fn(async (url: string) => {
    const r = routes[url] ?? routes[url.split('?')[0]]
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderApp(path = '/board') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}><AppRoutes /></MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => localStorage.clear())
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear() })

describe('Seletor global de Empresa', () => {
  it('filtra projetos em cascata, mantém o board global, propaga ?empresa= nos links e persiste no localStorage', async () => {
    mockApi()
    renderApp('/board')

    const empSel = await screen.findByRole('combobox', { name: 'Empresa' })
    const projSel = screen.getByRole('combobox', { name: 'Projeto' })
    expect(await screen.findByText('Card Pessoal')).toBeInTheDocument()
    expect(screen.getByText('Card Bravonix')).toBeInTheDocument()

    // Seleciona Bravonix (id 2).
    fireEvent.change(empSel, { target: { value: '2' } })

    await waitFor(() => {
      expect(within(projSel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Todos os projetos', 'turing'])
    })
    // O Board é global (como o Overview): o filtro da barra não o recorta.
    expect(screen.getByText('Card Pessoal')).toBeInTheDocument()
    expect(screen.getByText('Card Bravonix')).toBeInTheDocument()
    expect(localStorage.getItem(COMPANY_STORAGE_KEY)).toBe('2')

    const nav = screen.getByRole('navigation', { name: 'Principal' })
    expect(within(nav).getByRole('link', { name: /Projetos/ })).toHaveAttribute('href', '/projetos?empresa=2')
  })

  it('restaura a empresa salva no localStorage quando abre sem ?empresa= na URL', async () => {
    localStorage.setItem(COMPANY_STORAGE_KEY, '2')
    mockApi()
    renderApp('/board')

    const empSel = await screen.findByRole('combobox', { name: 'Empresa' })
    await waitFor(() => expect(empSel).toHaveValue('2'))
    expect(await screen.findByText('Card Bravonix')).toBeInTheDocument()
  })
})
