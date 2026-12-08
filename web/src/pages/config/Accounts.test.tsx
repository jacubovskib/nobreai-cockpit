import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AccountsPage } from './AccountsPage'
import type { Company, Project } from '../../api/types'

// O cadastro, o login, o Remover e o gancho do zsh (Accounts.tsx) seguem os
// mesmos na tela de Contas.

type Route = unknown | ((body: unknown) => unknown)
function mock(routes: Record<string, Route>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    const v = typeof r === 'function' ? (r as (b: unknown) => unknown)(JSON.parse(init?.body ?? '{}')) : r
    return new Response(JSON.stringify(v ?? {}), { status: m === 'POST' && url === '/api/accounts' ? 201 : 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && u === url).map(([, i]) => JSON.parse(i?.body ?? '{}'))

const FakeTerm = ({ id }: { id: string }) => <div>terminal {id}</div>
const projects: Project[] = [
  { id: 1, name: 'grupo', path: '/w/grupo', capture: true, base_branch: '', parent_id: null, kind: 'group' },
  { id: 2, name: 'api', path: '/w/grupo/api', capture: true, base_branch: '', parent_id: 1, kind: 'repo' },
]
function show(companies: Company[] = []) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><AccountsPage projects={projects} companies={companies} Term={FakeTerm} /></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

const logged = { logged_in: true, email: 'eu@x.com', org_name: 'Org', subscription_type: 'max' }
const unmanaged = { accounts: [{ name: '', config_dir: '/h/.claude', default: true, projects: 0, status: logged }], projects: null, managed: false }
const managed = {
  accounts: [
    { name: 'pessoal', config_dir: '/h/.claude', default: true, projects: 0, status: logged },
    { name: 'empresa', config_dir: '/h/.nobre/contas/empresa', default: false, projects: 1, status: { ...logged, email: 'eu@empresa.com' } },
  ],
  projects: { '1': 'empresa' }, managed: true,
}

describe('Contas do Claude na tela de Contas', () => {
  it('lista com status e esconde Remover na padrão', async () => {
    mock({ '/api/accounts': managed, '/api/shell-hook': { installed: true, zshrc: '/h/.zshrc' } })
    show()
    expect(await screen.findByText('logada como eu@empresa.com · Org · max')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Remover empresa' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Remover pessoal' })).not.toBeInTheDocument()
  })

  it('Remover pede confirmação, apaga do cadastro e diz onde a pasta ficou', async () => {
    const fn = mock({ '/api/accounts': managed, '/api/shell-hook': { installed: true, zshrc: '/h/.zshrc' }, 'DELETE /api/accounts/empresa': { kept_dir: '/h/.nobre/contas/empresa' } })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Remover empresa' }))
    // Primeiro clique só pergunta; Cancelar volta sem apagar.
    const ask = screen.getByRole('group', { name: 'Confirmar remoção de empresa' })
    expect(ask).toHaveTextContent('A pasta fica no disco')
    expect(calls(fn, 'DELETE', '/api/accounts/empresa')).toHaveLength(0)
    fireEvent.click(within(ask).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('group', { name: 'Confirmar remoção de empresa' })).toBeNull()
    expect(calls(fn, 'DELETE', '/api/accounts/empresa')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Remover empresa' }))
    fireEvent.click(within(screen.getByRole('group', { name: 'Confirmar remoção de empresa' })).getByRole('button', { name: 'Confirmar remoção' }))
    expect(await screen.findByText('Conta removida do cadastro. A pasta ficou em /h/.nobre/contas/empresa.')).toBeInTheDocument()
    expect(calls(fn, 'DELETE', '/api/accounts/empresa')).toHaveLength(1)
  })

  it('primeira conta pede o nome da atual, copia só o marcado e abre o login sozinha', async () => {
    const fn = mock({
      '/api/accounts': unmanaged,
      '/api/accounts/atual/copyable': { claude_md: true, settings: true, skills: ['a', 'b'], agents: null, commands: null, plugins: ['p1@mk'] },
      'POST /api/accounts': { account: { name: 'empresa', config_dir: '/h/.nobre/contas/empresa' }, login_terminal_id: 't9' },
    })
    show()
    fireEvent.click(await screen.findByRole('button', { name: '+ Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'Claude' }))
    fireEvent.change(screen.getByLabelText('Nome da conta'), { target: { value: 'empresa' } })
    expect(screen.getByLabelText('Como chamar a conta atual do ~/.claude?')).toHaveValue('pessoal')
    fireEvent.click(screen.getByLabelText(/Copiar de/))
    fireEvent.click(await screen.findByLabelText('a'))
    fireEvent.click(screen.getByRole('button', { name: 'Criar conta e fazer login' }))
    expect(await screen.findByText('terminal t9')).toBeInTheDocument()
    const [body] = calls(fn, 'POST', '/api/accounts')
    expect(body).toMatchObject({ name: 'empresa', default_name: 'pessoal', copy_from: 'pessoal', selection: { skills: ['a'], plugins: [], settings: false } })
  })

  it('Entrar de novo abre o login, que fecha o terminal quando a conta aparece logada', async () => {
    let n = 0
    const notYet = { ...managed, accounts: [managed.accounts[0], { ...managed.accounts[1], status: { ...logged, logged_in: false } }] }
    const fn = mock({
      '/api/accounts': managed,
      '/api/accounts?fresh=1': () => (n++ === 0 ? notYet : managed),
      '/api/shell-hook': { installed: true, zshrc: '/h/.zshrc' },
      'POST /api/accounts/empresa/login': { terminal_id: 't3' },
      'DELETE /api/terminals/t3?remove=1': {},
    })
    show()
    const card = await screen.findByRole('article', { name: 'Conta empresa' })
    fireEvent.click(within(card).getByRole('button', { name: 'Entrar de novo' }))
    expect(await screen.findByText('terminal t3')).toBeInTheDocument()
    expect(await screen.findByText(/Conta empresa logada ✓/, {}, { timeout: 4000 })).toBeInTheDocument()
    await waitFor(() => expect(calls(fn, 'DELETE', '/api/terminals/t3?remove=1')).toHaveLength(1))
  })

  it('gancho do zsh pede confirmação antes do POST', async () => {
    const fn = mock({ '/api/accounts': managed, '/api/shell-hook': { installed: false, zshrc: '/h/.zshrc' }, 'POST /api/shell-hook': { installed: true } })
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Ativar no zsh' }))
    expect(calls(fn, 'POST', '/api/shell-hook')).toHaveLength(0)
    expect(screen.getByText(/Vou acrescentar um bloco marcado ao seu \/h\/.zshrc/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    await waitFor(() => expect(calls(fn, 'POST', '/api/shell-hook')).toHaveLength(1))
  })

  it('etiqueta ativa na conta ativa de cada empresa, com o nome da empresa', async () => {
    mock({ '/api/accounts': { ...managed, active_by_company: { '2': 'empresa', '9': 'empresa' } }, '/api/shell-hook': { installed: true, zshrc: '/h/.zshrc' } })
    show([{ id: 2, name: 'Bravonix', color: '', allowed_providers: [], claude_accounts: ['empresa', 'pessoal'], claude_account: 'empresa', created_at: '' }])
    const card = await screen.findByRole('article', { name: 'Conta empresa' })
    expect(within(card).getByText('ativa')).toBeInTheDocument()
    // Empresa fora da lista (id 9) não quebra nem aparece.
    expect(within(card).getByText('Bravonix')).toBeInTheDocument()
    const other = screen.getByRole('article', { name: 'Conta pessoal' })
    expect(within(other).queryByText('ativa')).toBeNull()
  })

  it('sem active_by_company: nenhuma etiqueta', async () => {
    mock({ '/api/accounts': managed, '/api/shell-hook': { installed: true, zshrc: '/h/.zshrc' } })
    show()
    await screen.findByText('logada como eu@empresa.com · Org · max')
    expect(screen.queryByText('ativa')).toBeNull()
  })
})
