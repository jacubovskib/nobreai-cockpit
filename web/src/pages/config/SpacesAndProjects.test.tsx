import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Company, Project } from '../../api/types'
import { SpacesAndProjects } from './SpacesAndProjects'

function mock(routes: Record<string, unknown>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter>{ui}</MemoryRouter></QueryClientProvider>)
}

afterEach(() => vi.unstubAllGlobals())

const spaces: Company[] = [
  { id: 1, name: 'Pessoal', color: '', allowed_providers: [], claude_accounts: ['pessoal'], claude_account: 'pessoal', created_at: '2026-12-04T00:00:00Z' },
  { id: 2, name: 'Labs', color: '', allowed_providers: ['claude'], claude_accounts: ['extra'], claude_account: 'extra', created_at: '2026-12-04T00:00:00Z' },
]

const projects: Project[] = [
  { id: 10, name: 'cockpit', path: '/w/cockpit', capture: true, base_branch: 'main', parent_id: null, company_id: 1, kind: 'repo' },
  { id: 11, name: 'web', path: '/w/cockpit/web', capture: true, base_branch: '', parent_id: 10, company_id: 1, kind: 'repo' },
  { id: 20, name: 'lab-api', path: '/w/lab-api', capture: true, base_branch: 'develop', parent_id: null, company_id: 2, kind: 'repo' },
]

const baseRoutes = {
  '/api/cards': [{ id: 1, key: 'NAC-1', project_id: 10 }],
  '/api/settings': { account_switch_pct: 90 },
  '/api/accounts': {
    managed: true,
    accounts: [{ name: 'pessoal', default: true }, { name: 'extra', default: false }],
    projects: {},
  },
  '/api/platform-accounts': [],
  '/api/projects/10/suggestions': [],
  '/api/projects/20/suggestions': [],
}

describe('SpacesAndProjects (CRUD unificado)', () => {
  it('cria um novo espaço com agentes e contas do Claude no mesmo formulário', async () => {
    const fn = mock({
      ...baseRoutes,
      'POST /api/companies': { id: 3, name: 'Estudos', color: '', allowed_providers: ['claude'], claude_accounts: ['pessoal'], claude_account: 'pessoal', created_at: '2026-12-15T00:00:00Z' },
    })
    wrap(<SpacesAndProjects companies={spaces} projects={projects} />)

    fireEvent.click(screen.getByRole('button', { name: '+ Novo espaço' }))
    const form = await screen.findByRole('form', { name: 'Novo espaço' })
    fireEvent.change(within(form).getByLabelText('Nome do espaço'), { target: { value: 'Estudos' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Cor Roxo' }))
    fireEvent.click(within(form).getByLabelText('Somente os marcados:'))
    fireEvent.click(await within(form).findByLabelText('pessoal'))
    fireEvent.click(within(form).getByRole('button', { name: 'Criar espaço' }))

    await waitFor(() => {
      const postCall = fn.mock.calls.find(([u, i]) => u === '/api/companies' && i?.method === 'POST')
      expect(postCall).toBeDefined()
      expect(JSON.parse(postCall![1]!.body!)).toEqual({
        name: 'Estudos',
        color: '#A855F7',
        allowed_providers: ['claude'],
        claude_accounts: ['pessoal'],
      })
    })
  })

  it('remove espaço com projetos escolhendo mover para outro espaço (?move_to=)', async () => {
    const fn = mock({
      ...baseRoutes,
      'DELETE /api/companies/2?move_to=1': { ok: true },
    })
    wrap(<SpacesAndProjects companies={spaces} projects={projects} />)

    fireEvent.click(screen.getByRole('button', { name: 'Remover espaço Labs' }))
    const dialog = screen.getByRole('alertdialog', { name: 'Confirmar remoção do espaço Labs' })
    fireEvent.change(within(dialog).getByLabelText('Destino dos projetos'), { target: { value: '1' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Confirmar remoção' }))

    await waitFor(() => {
      expect(fn.mock.calls.some(([u, i]) => u === '/api/companies/2?move_to=1' && i?.method === 'DELETE')).toBe(true)
    })
  })

  it('edita nome, branch base e espaço de um projeto inline', async () => {
    const fn = mock({
      ...baseRoutes,
      'PATCH /api/projects/20': { ...projects[2], name: 'lab-core', base_branch: 'main', company_id: 1 },
    })
    wrap(<SpacesAndProjects companies={spaces} projects={projects} />)

    fireEvent.click(screen.getByRole('button', { name: 'Editar projeto lab-api' }))
    const form = screen.getByRole('form', { name: 'Formulário de edição de lab-api' })
    fireEvent.change(within(form).getByLabelText('Nome do projeto'), { target: { value: 'lab-core' } })
    fireEvent.change(within(form).getByLabelText('Branch base'), { target: { value: 'main' } })
    fireEvent.change(within(form).getByLabelText('Espaço de lab-api'), { target: { value: '1' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar alterações' }))

    await waitFor(() => {
      const patchCall = fn.mock.calls.find(([u, i]) => u === '/api/projects/20' && i?.method === 'PATCH')
      expect(patchCall).toBeDefined()
      expect(JSON.parse(patchCall![1]!.body!)).toEqual({
        name: 'lab-core',
        base_branch: 'main',
        company_id: 1,
      })
    })
  })

  it('remove projeto com sub-projetos escolhendo remover filhos junto (?force=true&children=delete)', async () => {
    const fn = mock({
      ...baseRoutes,
      'DELETE /api/projects/10?force=true&children=delete': { ok: true },
    })
    wrap(<SpacesAndProjects companies={spaces} projects={projects} />)

    await screen.findByText('1 card')
    fireEvent.click(screen.getByRole('button', { name: 'Remover projeto cockpit' }))
    const dialog = screen.getByRole('alertdialog', { name: 'Confirmar remoção de cockpit' })
    expect(within(dialog).getByText(/Este projeto tem 1 card/)).toBeInTheDocument()
    fireEvent.click(within(dialog).getByLabelText(/Remover os 1 sub-projeto junto/))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Confirmar remoção' }))

    await waitFor(() => {
      expect(fn.mock.calls.some(([u, i]) => u === '/api/projects/10?force=true&children=delete' && i?.method === 'DELETE')).toBe(true)
    })
  })
})
