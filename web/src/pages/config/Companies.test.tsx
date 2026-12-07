import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Companies } from './Companies'
import type { Company, Project } from '../../api/types'

type Route = unknown | ((body: unknown) => unknown)
function mock(routes: Record<string, Route>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    const v = typeof r === 'function' ? (r as (b: unknown) => unknown)(JSON.parse(init?.body ?? '{}')) : r
    return new Response(JSON.stringify(v ?? {}), { status: m === 'POST' && url === '/api/companies' ? 201 : 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

const companies: Company[] = [
  { id: 1, name: 'Pessoal', color: '', allowed_providers: [], claude_accounts: [], claude_account: '', created_at: '2026-12-04T00:00:00Z' },
  { id: 2, name: 'Bravonix', color: '#3987E5', allowed_providers: ['claude', 'kiro'], claude_accounts: ['empresa'], claude_account: 'empresa', created_at: '2026-12-04T00:00:00Z' },
]
const projects: Project[] = [
  { id: 1, name: 'cockpit', path: '/w/cockpit', capture: true, base_branch: 'main', parent_id: null, company_id: 1, kind: 'repo' },
  { id: 2, name: 'bravonix', path: '/w/bravonix', capture: true, base_branch: '', parent_id: null, company_id: 2, kind: 'group' },
  { id: 3, name: 'api', path: '/w/bravonix/api', capture: true, base_branch: 'main', parent_id: 2, company_id: 2, kind: 'repo' },
]
const managedAccounts = {
  accounts: [
    { name: 'pessoal', config_dir: '/h/.claude', default: true, projects: 0, status: null },
    { name: 'empresa', config_dir: '/h/.nobre/contas/empresa', default: false, projects: 1, status: null },
  ],
  projects: {},
  managed: true,
}

function show(cs = companies, ps = projects) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <Companies companies={cs} projects={ps} />
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('Companies', () => {
  it('lista empresas com providers permitidos, conta e contagem de projetos raiz', async () => {
    mock({ '/api/accounts': managedAccounts })
    show()
    expect(screen.getByText('Pessoal')).toBeInTheDocument()
    expect(screen.getByText('Bravonix')).toBeInTheDocument()
    expect(screen.getByText('Todos')).toBeInTheDocument()
    expect(screen.getByText('Claude Code')).toBeInTheDocument()
    expect(screen.getByText('Kiro')).toBeInTheDocument()
    expect(screen.getByText('empresa')).toBeInTheDocument()
  })

  it('cria empresa restringindo providers e escolhendo conta do Claude', async () => {
    const fn = mock({
      '/api/accounts': managedAccounts,
      'POST /api/companies': { id: 3, name: 'Acme', color: '', allowed_providers: ['claude', 'kiro'], claude_accounts: ['empresa'], claude_account: 'empresa', created_at: '2026-12-04T00:00:00Z' },
    })
    show()
    fireEvent.click(screen.getByRole('button', { name: '+ Nova empresa' }))
    fireEvent.change(screen.getByLabelText('Nome da empresa'), { target: { value: 'Acme' } })
    fireEvent.click(screen.getByLabelText('Somente os providers marcados:'))
    fireEvent.click(screen.getByLabelText('Kiro'))
    const accSelect = await screen.findByLabelText('Adicionar conta do Claude')
    fireEvent.change(accSelect, { target: { value: 'empresa' } })
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'Criar empresa' }))

    await waitFor(() => {
      const postCalls = fn.mock.calls.filter(([u, i]) => u === '/api/companies' && i?.method === 'POST')
      expect(postCalls).toHaveLength(1)
      expect(JSON.parse(postCalls[0][1]?.body ?? '{}')).toEqual({
        name: 'Acme',
        allowed_providers: ['claude', 'kiro'],
        claude_accounts: ['empresa'],
      })
    })
  })

  it('edita empresa existente e envia PATCH', async () => {
    const fn = mock({
      '/api/accounts': managedAccounts,
      'PATCH /api/companies/2': { ...companies[1], allowed_providers: [] },
    })
    show()
    const editButtons = screen.getAllByRole('button', { name: 'Editar' })
    fireEvent.click(editButtons[1])
    fireEvent.click(screen.getByLabelText('Todos os providers permitidos'))
    fireEvent.click(screen.getByRole('button', { name: 'Salvar empresa' }))

    await waitFor(() => {
      const patchCalls = fn.mock.calls.filter(([u, i]) => u === '/api/companies/2' && i?.method === 'PATCH')
      expect(patchCalls).toHaveLength(1)
      expect(JSON.parse(patchCalls[0][1]?.body ?? '{}')).toEqual({
        name: 'Bravonix',
        allowed_providers: [],
        claude_accounts: ['empresa'],
      })
    })
  })

  it('adiciona duas contas, sobe a segunda e envia claude_accounts em ordem', async () => {
    const fn = mock({
      '/api/accounts': { ...managedAccounts, accounts: [...managedAccounts.accounts, { name: 'bravonix', config_dir: '/h/b', default: false, projects: 0, status: null }] },
      'POST /api/companies': { id: 3, name: 'Acme', color: '', allowed_providers: [], claude_accounts: ['empresa', 'bravonix'], claude_account: 'empresa', created_at: '2026-12-04T00:00:00Z' },
    })
    show()
    fireEvent.click(screen.getByRole('button', { name: '+ Nova empresa' }))
    fireEvent.change(screen.getByLabelText('Nome da empresa'), { target: { value: 'Acme' } })
    const add = await screen.findByLabelText('Adicionar conta do Claude')
    fireEvent.change(add, { target: { value: 'bravonix' } })
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar conta' }))
    fireEvent.change(screen.getByLabelText('Adicionar conta do Claude'), { target: { value: 'empresa' } })
    fireEvent.click(screen.getByRole('button', { name: 'Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'Subir empresa' }))
    expect(screen.getByText('principal').parentElement).toHaveTextContent('empresa')
    fireEvent.click(screen.getByRole('button', { name: 'Criar empresa' }))
    await waitFor(() => {
      const c = fn.mock.calls.filter(([u, i]) => u === '/api/companies' && i?.method === 'POST')
      expect(c).toHaveLength(1)
      expect(JSON.parse(c[0][1]?.body ?? '{}').claude_accounts).toEqual(['empresa', 'bravonix'])
    })
  })

  it('remove uma conta da lista', async () => {
    const fn = mock({ '/api/accounts': managedAccounts, 'PATCH /api/companies/2': companies[1] })
    show()
    fireEvent.click(screen.getAllByRole('button', { name: 'Editar' })[1])
    fireEvent.click(await screen.findByRole('button', { name: 'Remover conta empresa' }))
    fireEvent.click(screen.getByRole('button', { name: 'Salvar empresa' }))
    await waitFor(() => {
      const c = fn.mock.calls.filter(([u, i]) => u === '/api/companies/2' && i?.method === 'PATCH')
      expect(JSON.parse(c[0][1]?.body ?? '{}').claude_accounts).toEqual([])
    })
  })

  it('a tabela mostra as contas separadas por vírgula', () => {
    mock({ '/api/accounts': managedAccounts })
    show([{ ...companies[1], claude_accounts: ['nobretech', 'bravonix'] }])
    expect(screen.getByText('nobretech, bravonix')).toBeInTheDocument()
  })

  it('ao lado da lista, a conta ativa com a etiqueta ativa; sem conta ativa, nenhuma etiqueta', () => {
    mock({ '/api/accounts': managedAccounts })
    const a = show([{ ...companies[1], claude_accounts: ['nobretech', 'bravonix'], active_claude_account: 'bravonix' }])
    const cell = screen.getByText('nobretech, bravonix').closest('td') as HTMLElement
    expect(within(cell).getByText('ativa')).toBeInTheDocument()
    expect(within(cell).getByText('bravonix')).toBeInTheDocument()
    a.unmount()
    show()
    expect(screen.queryByText('ativa')).toBeNull()
  })

  describe('troca automática desligada', () => {
    const off = 'Troca automática desligada (limite 0 em Configuração)'
    it('junto da lista da empresa com mais de uma conta, com o limite 0', async () => {
      mock({ '/api/accounts': managedAccounts, '/api/settings': { account_switch_pct: 0 } })
      show([{ ...companies[1], claude_accounts: ['nobretech', 'bravonix'] }, companies[0]])
      const cell = screen.getByText('nobretech, bravonix').closest('td') as HTMLElement
      expect(await within(cell).findByText(off)).toBeInTheDocument()
      expect(screen.getAllByText(off)).toHaveLength(1)
    })
    it('não aparece com o limite acima de 0 nem com uma conta só', async () => {
      const fn = mock({ '/api/accounts': managedAccounts, '/api/settings': { account_switch_pct: 90 } })
      const a = show([{ ...companies[1], claude_accounts: ['nobretech', 'bravonix'] }])
      await waitFor(() => expect(fn.mock.calls.some(([u]) => u === '/api/settings')).toBe(true))
      await new Promise((r) => setTimeout(r, 20))
      expect(screen.queryByText(off)).toBeNull()
      a.unmount()
      mock({ '/api/accounts': managedAccounts, '/api/settings': { account_switch_pct: 0 } })
      show()
      expect(await screen.findByText('empresa')).toBeInTheDocument()
      await new Promise((r) => setTimeout(r, 20))
      expect(screen.queryByText(off)).toBeNull()
    })
  })
})
