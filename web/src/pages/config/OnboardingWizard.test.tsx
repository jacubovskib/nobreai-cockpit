import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { OnboardingWizard, ONBOARDING_DISMISSED_KEY } from './OnboardingWizard'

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

beforeEach(() => localStorage.clear())
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear() })

describe('OnboardingWizard', () => {
  it('configura agentes pendentes em um clique e permite avançar pelos 3 passos', async () => {
    const onComplete = vi.fn()
    const fn = mock({
      '/api/agents': [
        { agent: 'claude', installable: true, status_line: true, spends_credits: false, detection: { found: true, path: '/bin/claude', version: '1.0', checks: [{ key: 'hooks', label: 'Hooks', ok: false }] } },
        { agent: 'agy', installable: true, status_line: false, spends_credits: false, detection: { found: true, path: '/bin/agy', version: '1.5', checks: [{ key: 'hooks', label: 'Hooks', ok: true }] } },
      ],
      '/api/companies': [
        { id: 1, name: 'Pessoal', color: '', allowed_providers: [], claude_accounts: [], claude_account: '', created_at: '2026-12-04T00:00:00Z' },
      ],
      '/api/projects': [
        { id: 10, name: 'meu-app', path: '/w/meu-app', capture: true, base_branch: 'main', parent_id: null, company_id: 1, kind: 'repo' },
      ],
      'POST /api/agents/claude/install': { messages: ['Hooks do Claude instalados.'] },
      'POST /api/companies': { id: 2, name: 'Labs', color: '', allowed_providers: [], claude_accounts: [], claude_account: '', created_at: '2026-12-15T00:00:00Z' },
      'PATCH /api/projects/10': { id: 10, name: 'meu-app', path: '/w/meu-app', capture: true, base_branch: 'main', parent_id: null, company_id: 2, kind: 'repo' },
    })

    wrap(<OnboardingWizard onComplete={onComplete} />)

    // Passo 1: configura agente encontrado
    const installBtn = await screen.findByRole('button', { name: 'Configurar agente encontrado' })
    fireEvent.click(installBtn)
    await waitFor(() => {
      expect(fn.mock.calls.some(([u, i]) => u === '/api/agents/claude/install' && i?.method === 'POST')).toBe(true)
    })

    // Avança para o passo 2
    fireEvent.click(screen.getByRole('button', { name: /Continuar para projetos/ }))
    expect(await screen.findByText('1 projeto cadastrado')).toBeInTheDocument()

    // Avança para o passo 3 e cria um espaço movendo o projeto
    fireEvent.click(screen.getByRole('button', { name: /Continuar →/ }))
    fireEvent.click(screen.getByRole('button', { name: '+ Criar novo espaço' }))
    fireEvent.change(screen.getByLabelText('Nome do espaço'), { target: { value: 'Labs' } })
    fireEvent.click(screen.getByLabelText('meu-app'))
    fireEvent.click(screen.getByRole('button', { name: 'Criar espaço' }))

    await waitFor(() => {
      expect(fn.mock.calls.some(([u, i]) => u === '/api/companies' && i?.method === 'POST')).toBe(true)
      expect(fn.mock.calls.some(([u, i]) => u === '/api/projects/10' && i?.method === 'PATCH')).toBe(true)
    })

    // Conclui o onboarding
    fireEvent.click(screen.getByRole('button', { name: 'Concluir configuração' }))
    expect(onComplete).toHaveBeenCalledTimes(1)
    expect(localStorage.getItem(ONBOARDING_DISMISSED_KEY)).toBe('1')
  })
})
