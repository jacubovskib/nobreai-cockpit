import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ContinuePanel } from '../pages/card/ContinuePanel'
import { NewTerminal } from '../pages/terminals/NewTerminal'
import type { Company, Project } from '../api/types'

const agentsResp = [
  { agent: 'claude', detection: { found: true, path: '/bin/claude', version: '1', checks: [] }, installable: true, status_line: true, spends_credits: false },
  { agent: 'kiro', detection: { found: true, path: '/bin/kiro', version: '1', checks: [] }, installable: true, status_line: false, spends_credits: true },
]
const kiroOnly: Company = {
  id: 2, name: 'Bravonix', color: '', allowed_providers: ['kiro'], claude_accounts: [], claude_account: '', created_at: '2026-12-04T00:00:00Z',
}
const projects: Project[] = [
  { id: 1, name: 'api', path: '/w/api', capture: true, base_branch: 'main', parent_id: null, company_id: 2, kind: 'repo' },
]

function mockFetch(routes: Record<string, unknown>) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const v = routes[url]
    if (v === undefined) return new Response('{"error":"404"}', { status: 404 })
    return new Response(JSON.stringify(v), { status: 200 })
  }))
}

afterEach(() => vi.unstubAllGlobals())

describe('Política de providers na UI', () => {
  it('ContinuePanel desabilita provider proibido pela empresa e seleciona o permitido', async () => {
    mockFetch({ '/api/agents': agentsResp, '/api/prompts': [], '/api/settings': { launch_mode: 'background' } })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <ContinuePanel cardKey="NAC-1" enabled lastAgent="claude" company={kiroOnly} />
      </QueryClientProvider>,
    )
    const claudeBtn = await screen.findByRole('radio', { name: /Claude Code/ })
    const kiroBtn = screen.getByRole('radio', { name: /Kiro/ })
    expect(claudeBtn).toBeDisabled()
    expect(claudeBtn).toHaveTextContent('não permitido em Bravonix')
    expect(kiroBtn).not.toBeDisabled()
    expect(kiroBtn).toHaveAttribute('aria-checked', 'true')
  })

  it('NewTerminal desabilita opção de agente proibido pela empresa do projeto', async () => {
    mockFetch({ '/api/agents': agentsResp, '/api/companies': [kiroOnly] })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <NewTerminal projects={projects} cards={[]} defaultProjectId={1} onCreated={() => {}} onClose={() => {}} />
      </QueryClientProvider>,
    )
    await waitFor(() => {
      const claudeOpt = screen.getByRole('option', { name: /Claude Code/ }) as HTMLOptionElement
      expect(claudeOpt.disabled).toBe(true)
      expect(claudeOpt.textContent).toContain('não permitido em Bravonix')
    })
    const select = screen.getByLabelText('Agente') as HTMLSelectElement
    expect(select.value).toBe('kiro')
  })
})
