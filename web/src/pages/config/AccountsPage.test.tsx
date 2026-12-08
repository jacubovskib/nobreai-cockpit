import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { AccountsPage, AccountsScreen } from './AccountsPage'
import type { Company, Project } from '../../api/types'

type Route = unknown | ((body: unknown) => unknown)
function mock(routes: Record<string, Route>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    const v = typeof r === 'function' ? (r as (b: unknown) => unknown)(JSON.parse(init?.body ?? '{}')) : r
    return new Response(JSON.stringify(v ?? {}), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && u === url).map(([, i]) => JSON.parse(i?.body ?? '{}'))

const FakeTerm = ({ id }: { id: string }) => <div>terminal {id}</div>
const company = (id: number, name: string, accs: string[], allowed: string[] = []): Company =>
  ({ id, name, color: '', allowed_providers: allowed, claude_accounts: accs, claude_account: accs[0] ?? '', created_at: '' })
const companies = [company(3, 'NobreTech', ['nobretech', 'bravonix']), company(2, 'Bravonix', ['bravonix'])]
const projects: Project[] = [
  { id: 10, name: 'turing-back', path: '/w/turing-back', capture: true, base_branch: '', parent_id: null, company_id: 2, kind: 'repo' },
  { id: 11, name: 'mscloud', path: '/w/mscloud', capture: true, base_branch: '', parent_id: null, company_id: 3, kind: 'repo' },
]
const logged = { logged_in: true, email: 'eu@x.com', org_name: 'Org', subscription_type: 'max' }
const accounts = {
  accounts: [
    { name: 'nobretech', config_dir: '/h/.claude', default: true, projects: 0, status: logged },
    { name: 'bravonix', config_dir: '/h/.nobre/contas/bravonix', default: false, projects: 1, status: { ...logged, email: 'eu@bravonix.com' } },
  ],
  projects: { '10': 'bravonix' }, managed: true,
}
const win = (used_pct: number, expired = false) => ({ used_pct, resets_at: null, received_at: '2026-12-08T10:00:00Z', expired })
const plan = {
  five_hour: null, seven_day: null, history: { five_hour: null, seven_day: null }, warn_pct: 80,
  accounts: [
    { name: 'nobretech', default: true, five_hour: win(3), seven_day: win(8), history: { five_hour: null, seven_day: null } },
    { name: 'bravonix', default: false, five_hour: win(92, true), seven_day: null, history: { five_hour: null, seven_day: null } },
  ],
}
const base = {
  '/api/accounts': accounts,
  '/api/plan-limits?hours=24': plan,
  '/api/settings': { account_switch_pct: 90 },
  '/api/shell-hook': { installed: true, zshrc: '/h/.zshrc' },
}

function show(extra: { platforms?: ReactNode; onAddPlatform?: (p: 'github' | 'trello') => void } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><AccountsPage projects={projects} companies={companies} Term={FakeTerm} {...extra} /></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

describe('AccountsPage', () => {
  it('mostra um cartão por conta com 5h e Semanal', async () => {
    mock(base)
    show()
    const nobre = await screen.findByRole('article', { name: 'Conta nobretech' })
    const brav = screen.getByRole('article', { name: 'Conta bravonix' })
    for (const card of [nobre, brav]) {
      expect(within(card).getByText('5h')).toBeInTheDocument()
      expect(within(card).getByText('Semanal')).toBeInTheDocument()
    }
    expect(await within(nobre).findByText('3%')).toBeInTheDocument()
    expect(within(nobre).getByText('8%')).toBeInTheDocument()
    // Leitura vencida e ausente: "sem leitura", nunca o percentual antigo.
    await waitFor(() => expect(within(brav).getAllByText('sem leitura')).toHaveLength(2))
    expect(within(brav).queryByText('92%')).toBeNull()
  })

  it('mostra o horário de reinício quando a leitura traz', async () => {
    const later = new Date(Date.now() + 9 * 24 * 3600 * 1000).toISOString()
    const withReset = { ...plan, accounts: [{ ...plan.accounts[0], five_hour: { ...win(3), resets_at: later }, seven_day: { ...win(8), resets_at: later } }, plan.accounts[1]] }
    mock({ ...base, '/api/plan-limits?hours=24': withReset })
    show()
    const card = await screen.findByRole('article', { name: 'Conta nobretech' })
    expect(await within(card).findByText(/^· reinicia \d{2}:\d{2}$/)).toBeInTheDocument()
    expect(within(card).getByText(/^· reinicia (dom|seg|ter|qua|qui|sex|sáb) \d{2}:\d{2}$/)).toBeInTheDocument()
  })

  it('sem /api/plan-limits as barras dizem sem leitura', async () => {
    const { '/api/plan-limits?hours=24': _, ...rest } = base
    mock(rest)
    show()
    const card = await screen.findByRole('article', { name: 'Conta nobretech' })
    expect(within(card).getAllByText('sem leitura')).toHaveLength(2)
  })

  it('mostra onde a conta está atribuída, com o papel na empresa', async () => {
    mock(base)
    show()
    const nobre = await screen.findByRole('article', { name: 'Conta nobretech' })
    const brav = screen.getByRole('article', { name: 'Conta bravonix' })
    expect(within(nobre).getByText('NobreTech · principal')).toBeInTheDocument()
    expect(within(brav).getByText('NobreTech · reserva 2')).toBeInTheDocument()
    expect(within(brav).getByText('Bravonix · principal')).toBeInTheDocument()
    expect(within(brav).getByText('projeto turing-back')).toBeInTheDocument()
    expect(within(nobre).queryByText('projeto turing-back')).toBeNull()
  })

  it('salvar o limite de troca envia só account_switch_pct', async () => {
    const fn = mock({ ...base, 'PUT /api/settings': { account_switch_pct: 80 } })
    show()
    const sec = await screen.findByRole('region', { name: 'Troca de conta' })
    const pct = await within(sec).findByLabelText('Limite de troca de conta (%)')
    expect(pct).toHaveValue('90')
    fireEvent.change(pct, { target: { value: '80' } })
    fireEvent.click(within(sec).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(calls(fn, 'PUT', '/api/settings')).toEqual([{ account_switch_pct: 80 }]))
  })

  it('limite de troca fora de 0 ou 50 a 100 não salva', async () => {
    const fn = mock(base)
    show()
    const sec = await screen.findByRole('region', { name: 'Troca de conta' })
    fireEvent.change(await within(sec).findByLabelText('Limite de troca de conta (%)'), { target: { value: '30' } })
    fireEvent.click(within(sec).getByRole('button', { name: 'Salvar' }))
    expect(await within(sec).findByRole('alert')).toBeInTheDocument()
    expect(calls(fn, 'PUT', '/api/settings')).toHaveLength(0)
  })

  it('o gancho do zsh continua presente, depois das plataformas', async () => {
    mock(base)
    show({ platforms: <section aria-label="Plataformas">plataformas</section> })
    const hook = await screen.findByRole('article', { name: 'Gancho do zsh' })
    const plat = screen.getByRole('region', { name: 'Plataformas' })
    const cards = screen.getByRole('article', { name: 'Conta bravonix' })
    expect(cards.compareDocumentPosition(plat) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(plat.compareDocumentPosition(hook) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('+ Adicionar conta escolhe o provider: Claude abre o cadastro, GitHub chama o callback', async () => {
    mock(base)
    const onAddPlatform = vi.fn()
    show({ onAddPlatform })
    fireEvent.click(await screen.findByRole('button', { name: '+ Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'GitHub' }))
    expect(onAddPlatform).toHaveBeenCalledWith('github')
    fireEvent.click(screen.getByRole('button', { name: '+ Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'Trello' }))
    expect(onAddPlatform).toHaveBeenLastCalledWith('trello')
    fireEvent.click(screen.getByRole('button', { name: '+ Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'Claude' }))
    expect(screen.getByRole('form', { name: 'Adicionar conta' })).toBeInTheDocument()
  })

  it('+ Adicionar conta fica no fim, depois das Plataformas, fora do bloco do Claude', async () => {
    mock(base)
    show({ platforms: <section aria-label="Plataformas">plataformas</section>, onAddPlatform: vi.fn() })
    const add = await screen.findByRole('button', { name: '+ Adicionar conta' })
    const plat = screen.getByRole('region', { name: 'Plataformas' })
    expect(plat.compareDocumentPosition(add) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(within(screen.getByRole('region', { name: 'Agentes · Claude' })).queryByRole('button', { name: '+ Adicionar conta' })).toBeNull()
  })

  it('na tela de Contas, GitHub no + Adicionar conta abre o formulário da plataforma', async () => {
    mock({ ...base, '/api/platform-accounts': [] })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><AccountsScreen projects={projects} companies={companies} Term={FakeTerm} /></QueryClientProvider>)
    expect(await screen.findByRole('region', { name: 'Plataformas' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '+ Adicionar conta' }))
    const gh = screen.getByRole('button', { name: 'GitHub' })
    expect(gh).toBeEnabled()
    fireEvent.click(gh)
    const form = screen.getByRole('form', { name: 'Adicionar conta do GitHub' })
    fireEvent.click(within(form).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('form', { name: 'Adicionar conta do GitHub' })).toBeNull()
  })

  it('com a área segura indisponível (503), GitHub e Trello ficam desligados no seletor', async () => {
    const fn = mock({ ...base, '/api/platform-accounts': { error: 'indisponível' } })
    const real = fn.getMockImplementation()!
    fn.mockImplementation(async (url, init) => (url === '/api/platform-accounts' ? new Response('{"error":"Área segura indisponível"}', { status: 503 }) : real(url, init)))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><AccountsScreen projects={projects} companies={companies} Term={FakeTerm} /></QueryClientProvider>)
    await screen.findByText(/Área segura indisponível \(no modo demo/)
    fireEvent.click(screen.getByRole('button', { name: '+ Adicionar conta' }))
    for (const n of ['GitHub', 'Trello']) {
      const b = screen.getByRole('button', { name: n })
      expect(b).toBeDisabled()
      expect(b).toHaveAttribute('title', 'Área segura indisponível')
    }
    expect(screen.getByRole('button', { name: 'Claude' })).toBeEnabled()
  })

  it('+ Adicionar conta some enquanto o formulário do GitHub está aberto e volta ao cancelar', async () => {
    mock({ ...base, '/api/platform-accounts': [] })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><AccountsScreen projects={projects} companies={companies} Term={FakeTerm} /></QueryClientProvider>)
    fireEvent.click(await screen.findByRole('button', { name: '+ Adicionar conta' }))
    fireEvent.click(screen.getByRole('button', { name: 'GitHub' }))
    const form = screen.getByRole('form', { name: 'Adicionar conta do GitHub' })
    expect(screen.queryByRole('button', { name: '+ Adicionar conta' })).toBeNull()
    fireEvent.click(within(form).getByRole('button', { name: 'Cancelar' }))
    expect(screen.getByRole('button', { name: '+ Adicionar conta' })).toBeInTheDocument()
  })

  it('Atribuir… abre o diálogo da conta', async () => {
    mock(base)
    show()
    const brav = await screen.findByRole('article', { name: 'Conta bravonix' })
    fireEvent.click(within(brav).getByRole('button', { name: 'Atribuir…' }))
    expect(screen.getByRole('dialog', { name: 'Atribuir “bravonix” (Claude)' })).toBeInTheDocument()
  })

  it('sem cadastro gerenciado não oferece Atribuir… nem Entrar de novo', async () => {
    mock({ ...base, '/api/accounts': { accounts: [{ name: '', config_dir: '/h/.claude', default: true, projects: 0, status: logged }], projects: null, managed: false } })
    show()
    const card = await screen.findByRole('article', { name: 'Conta atual' })
    expect(within(card).queryByRole('button', { name: 'Atribuir…' })).toBeNull()
    expect(within(card).queryByRole('button', { name: 'Entrar de novo' })).toBeNull()
  })
})
