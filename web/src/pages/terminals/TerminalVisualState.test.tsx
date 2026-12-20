import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { TerminalInfo } from '../../api/terminals'
import type { Company, Project } from '../../api/types'
import { TerminalPanel, type PanelTab } from './TerminalPanel'

vi.mock('../../ui/LazyTerminalView', () => ({
  LazyTerminalView: () => <div data-testid="mock-term" />,
}))

const term = (id: string, title: string): TerminalInfo => ({
  id,
  card_key: '',
  agent: 'claude',
  origin: 'plataforma',
  title,
  dir: '/w/app',
  pid: 100,
  started_at: '2026-12-18T10:00:00Z',
  ended_at: null,
  exit_code: null,
  cols: 80,
  rows: 24,
  clients: 1,
})

const compA: Company = { id: 1, name: 'Pessoal', color: '#10B981', allowed_providers: [], claude_accounts: [], claude_account: '', created_at: '' }
const compB: Company = { id: 2, name: 'Labs', color: '#A855F7', allowed_providers: [], claude_accounts: [], claude_account: '', created_at: '' }
const projects: Project[] = [
  { id: 1, name: 'app-a', path: '/w/a', capture: true, base_branch: 'main', parent_id: null, company_id: 1, kind: 'repo' },
  { id: 2, name: 'app-b', path: '/w/b', capture: true, base_branch: 'main', parent_id: null, company_id: 2, kind: 'repo' },
]

describe('Cor do espaço e estados nas abas do TerminalPanel', () => {
  it('destaca cor do espaço e estados aguardando, trabalhando, terminou e idle nas abas', () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('[]', { status: 200 })))
    const tabs: PanelTab[] = [
      { t: term('t1', 'Aba 1'), label: 'Aba 1', project: projects[0], company: compA, activity: 'waiting', cardKey: '', ctxPct: null },
      { t: term('t2', 'Aba 2'), label: 'Aba 2', project: projects[1], company: compB, activity: 'working', cardKey: '', ctxPct: null },
      { t: term('t3', 'Aba 3'), label: 'Aba 3', project: projects[0], company: compA, activity: 'done', cardKey: '', ctxPct: null },
      { t: term('t4', 'Aba 4'), label: 'Aba 4', project: projects[1], company: compB, activity: 'idle', cardKey: '', ctxPct: null },
    ]
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { container } = render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <TerminalPanel
            tabs={tabs}
            active="t1"
            projects={projects}
            ctxLimit={80}
            escCloses
            onActivate={() => {}}
            onClosed={() => {}}
            onCloseFailed={() => {}}
            onClose={() => {}}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const tab1 = container.querySelector('[data-tab-id="t1"]') as HTMLElement
    const tab2 = container.querySelector('[data-tab-id="t2"]') as HTMLElement
    const tab3 = container.querySelector('[data-tab-id="t3"]') as HTMLElement
    const tab4 = container.querySelector('[data-tab-id="t4"]') as HTMLElement

    expect(tab1).toHaveAttribute('data-space-color', '#10B981')
    expect(tab1).toHaveAttribute('data-activity', 'waiting')
    expect(tab1).toHaveClass('term-attention-waiting')
    expect(tab2).toHaveAttribute('data-space-color', '#A855F7')
    expect(tab2).toHaveAttribute('data-activity', 'working')
    expect(tab3).toHaveAttribute('data-activity', 'done')
    expect(tab4).toHaveAttribute('data-activity', 'idle')

    expect(screen.getByText('Aguardando')).toBeInTheDocument()
    expect(screen.getByText('Trabalhando')).toBeInTheDocument()
    expect(screen.getByText('Terminou')).toBeInTheDocument()
    expect(tab4.querySelector('[data-terminal-state="idle"]')).not.toBeNull()

    vi.unstubAllGlobals()
  })
})
