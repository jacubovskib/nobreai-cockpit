import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Worktrees } from './Worktrees'
import type { ProjectWorktrees } from '../api/types'
import { ago, res, session, wt } from './worktreeFixtures'

function mockApi(routes: Record<string, unknown>) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const r = routes[url]
    if (r === undefined) return new Response('{}', { status: 404 })
    return new Response(JSON.stringify(r), { status: 200 })
  }))
}
function wrap(at = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}><Worktrees /></MemoryRouter></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

const data: ProjectWorktrees[] = [
  {
    project: { id: 1, name: 'api', path: '/w/api', capture: true, base_branch: '', parent_id: null, kind: 'repo' },
    error: '',
    worktrees: [
      { ...wt, path: '/w/api', branch: 'main', main: true, cards: [],
        sessions: [session({ id: 'claude:fim', live: false, ended_at: ago(120) })] },
      { ...wt, path: '/w/api-oauth', branch: 'feat/oauth', main: false, locked: true,
        cards: [{ key: 'NAC-7', title: 'Login com OAuth', column: 'em_andamento' }, { key: 'NAC-9', title: 'Refresh token', column: 'backlog' }],
        sessions: [session({ id: 'claude:oauth', cwd: '/w/api-oauth', worktree: '/w/api-oauth', worktree_linked: true, branch: 'feat/oauth',
          last_activity: 'Edit auth/oauth.go', card: { key: 'NAC-7', title: 'Login com OAuth', column: 'em_andamento' } })],
        resources: res({ cpu_pct: 180, rss_bytes: 1288490188, procs: 7, disk: { bytes: 3650722201, measured_at: ago(4), pending: false },
          top: [{ pid: 20, comm: 'node', cpu_pct: 120, rss_bytes: 943718400 }] }) },
      { ...wt, path: '/w/api-vazio', branch: '', detached: true, main: false, cards: [], sessions: [] },
    ],
    orphans: [session({ id: 'claude:orfa', worktree: '/w/api-sumiu', worktree_linked: true, pid_dead_at: ago(5), live: false })],
  },
  { project: { id: 2, name: 'solto', path: '/w/solto', capture: true, base_branch: '', parent_id: null, kind: 'repo' }, error: 'não consegui listar os worktrees de /w/solto: não é um repositório git?', worktrees: [], orphans: [] },
]

describe('Worktrees · projeto', () => {
  it('com ?projeto=2 mostra só a seção do projeto 2', async () => {
    mockApi({ '/api/worktrees': data, '/api/projects': data.map((d) => d.project) })
    wrap('/worktrees?projeto=2')
    expect(await screen.findByRole('heading', { name: 'solto' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'api' })).toBeNull()
  })
  it('com filtro e nenhuma seção mostra a mensagem', async () => {
    mockApi({ '/api/worktrees': [data[0]], '/api/projects': data.map((d) => d.project) })
    wrap('/worktrees?projeto=2')
    expect(await screen.findByText('Nenhum worktree neste projeto.')).toBeInTheDocument()
  })
})

describe('Worktrees', () => {
  it('cada cartão é um link enxuto para o detalhe', async () => {
    mockApi({ '/api/worktrees': data })
    wrap()
    const oauth = await screen.findByRole('link', { name: /api-oauth/ })
    expect(oauth).toHaveAttribute('href', '/worktrees/detalhe?project=1&path=%2Fw%2Fapi-oauth')
    expect(within(oauth).getByText('feat/oauth')).toBeInTheDocument()
    expect(within(oauth).getByText('worktree ligado')).toBeInTheDocument()
    expect(within(oauth).getByText('travado')).toBeInTheDocument()
    expect(within(oauth).getByText('a1b2c3d')).toBeInTheDocument()
    expect(within(oauth).getByText(/1 agente ao vivo · NAC-7/)).toBeInTheDocument()
    expect(within(oauth).getByText(/2 cards no branch/)).toBeInTheDocument()
    // Recursos numa linha só; detalhes (processos, atividade) ficam na página.
    expect(within(oauth).getByText('CPU 15% · 1,2 GB · 3,4 GB em disco')).toBeInTheDocument()
    expect(within(oauth).queryByText('Edit auth/oauth.go')).not.toBeInTheDocument()
    expect(within(oauth).queryByText('node')).not.toBeInTheDocument()
    expect(within(oauth).queryByRole('link')).not.toBeInTheDocument()

    const main = screen.getByRole('link', { name: /^api main/ })
    expect(within(main).getByText('principal')).toBeInTheDocument()
    expect(within(main).getByText(/último agente há 2 h/)).toBeInTheDocument()

    const empty = screen.getByRole('link', { name: /api-vazio/ })
    expect(within(empty).getByText('HEAD destacado')).toBeInTheDocument()
    expect(within(empty).getByText('Nenhum agente nas últimas 24 h')).toBeInTheDocument()
  })

  it('resume os agentes vivos, lista sessões em worktrees removidos e erros do projeto', async () => {
    mockApi({ '/api/worktrees': data })
    wrap()
    expect(await screen.findByText(/3 worktrees · 1 agente ao vivo · 15% da CPU · 1,2 GB de memória/)).toBeInTheDocument()
    const orphans = screen.getByRole('region', { name: /Sessões em worktrees que não existem mais/ })
    expect(within(orphans).getByText('/w/api-sumiu')).toBeInTheDocument()
    expect(within(orphans).getByText(/processo encerrado há 5 min/)).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('não é um repositório git?')
  })

  it('antes da segunda amostra mostra que a CPU está sendo medida', async () => {
    const warming: ProjectWorktrees[] = [{ ...data[0], orphans: [], worktrees: [{ ...data[0].worktrees[0], resources: res({ ready: false, rss_bytes: 1048576, disk: { bytes: 0, measured_at: null, pending: true } }) }] }]
    mockApi({ '/api/worktrees': warming })
    wrap()
    const main = await screen.findByRole('link', { name: /^api main/ })
    expect(within(main).getByText('CPU medindo… · 1 MB · disco medindo…')).toBeInTheDocument()
  })

  it('sem projetos explica como cadastrar', async () => {
    mockApi({ '/api/worktrees': [] })
    wrap()
    expect(await screen.findByText(/Nenhum projeto cadastrado/)).toBeInTheDocument()
  })
})

describe('Worktrees · família', () => {
  const grupo: ProjectWorktrees = { project: { id: 10, name: 'loja', path: '', capture: true, base_branch: '', parent_id: null, kind: 'group' }, error: '', worktrees: [], orphans: [] }
  const filho: ProjectWorktrees = { project: { id: 11, name: 'web', path: '/w/web', capture: true, base_branch: '', parent_id: 10, kind: 'repo' }, error: '', worktrees: [], orphans: [] }
  it('grupo vira cabeçalho com os repositórios dos filhos abaixo', async () => {
    mockApi({ '/api/worktrees': [grupo, filho], '/api/projects': [grupo.project, filho.project] })
    wrap('/worktrees')
    const head = await screen.findByRole('heading', { name: 'loja' })
    const child = screen.getByRole('heading', { name: 'loja › web' })
    expect(head.compareDocumentPosition(child) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getByText('grupo')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
  })
  it('group with folder renders as header without git', async () => {
    const comPasta: ProjectWorktrees = { ...grupo, project: { ...grupo.project, path: '/w/loja' } }
    mockApi({ '/api/worktrees': [comPasta, filho], '/api/projects': [comPasta.project, filho.project] })
    wrap('/worktrees')
    expect(await screen.findByRole('heading', { name: 'loja' })).toBeInTheDocument()
    expect(screen.getByText('grupo')).toBeInTheDocument()
    expect(screen.queryByText('/w/loja')).toBeNull()
    expect(screen.getAllByText(/agentes ao vivo/)).toHaveLength(1) // só o filho mostra contagem de git
    expect(screen.queryByRole('alert')).toBeNull()
  })
  it('com um app selecionado mostra a seção do repositório do pai', async () => {
    const pai: ProjectWorktrees = { project: { id: 20, name: 'mono', path: '/w/mono', capture: true, base_branch: '', parent_id: null, kind: 'repo' }, error: '', worktrees: [{ ...wt, path: '/w/mono', branch: 'main', main: true, cards: [], sessions: [] }], orphans: [] }
    const app = { id: 21, name: 'web', path: '/w/mono/web', capture: true, base_branch: '', parent_id: 20, kind: 'repo' }
    mockApi({ '/api/worktrees': [pai], '/api/projects': [pai.project, app] })
    wrap('/worktrees?projeto=21')
    expect(await screen.findByRole('heading', { name: 'mono' })).toBeInTheDocument()
    expect(screen.queryByText('Nenhum worktree neste projeto.')).toBeNull()
  })

  it('filtra prontos para limpar e cria novo worktree via POST /api/worktrees', async () => {
    const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if (url === '/api/worktrees' && init?.method === 'POST') {
        return new Response(JSON.stringify({ project_id: 1, path: '/w/api-feat-y', branch: 'feat/y' }), { status: 201 })
      }
      if (url === '/api/worktrees') return new Response(JSON.stringify(data), { status: 200 })
      if (url === '/api/projects') return new Response(JSON.stringify(data.map((d) => d.project)), { status: 200 })
      if (url === '/api/cards') return new Response(JSON.stringify([]), { status: 200 })
      return new Response('{}', { status: 404 })
    })
    vi.stubGlobal('fetch', fn)
    wrap('/worktrees')
    await screen.findByRole('link', { name: /api-vazio/ })
    fireEvent.click(screen.getByRole('button', { name: /Prontos para limpar/ }))
    expect(screen.getByRole('link', { name: /api-vazio/ })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /api-oauth/ })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: '+ Novo worktree' }))
    fireEvent.change(screen.getByLabelText('Nome da branch'), { target: { value: 'feat/y' } })
    fireEvent.click(screen.getByLabelText('Abrir terminal / agente ao criar'))
    fireEvent.click(screen.getByRole('button', { name: 'Criar worktree' }))
    await waitFor(() => expect(fn.mock.calls.some(([u, i]) => u === '/api/worktrees' && i?.method === 'POST')).toBe(true))
  })

  it('mostra sugestões de limpeza para duplicados e integrados e filtra por Iguais', async () => {
    const withCleanup: ProjectWorktrees[] = [
      {
        ...data[0],
        worktrees: [
          data[0].worktrees[0],
          {
            ...wt,
            path: '/w/api-copia',
            branch: 'feat/copia',
            main: false,
            cards: [],
            sessions: [],
            git_summary: {
              dirty: false,
              changes: 0,
              base: 'main',
              ahead: 0,
              behind: 0,
              merged_in_base: true,
              cleanup_reason: 'duplicate',
              duplicate_of: 'api',
            },
          },
          {
            ...wt,
            path: '/w/api-merged',
            branch: 'feat/merged',
            main: false,
            cards: [],
            sessions: [],
            git_summary: {
              dirty: false,
              changes: 0,
              base: 'main',
              ahead: 0,
              behind: 0,
              merged_in_base: true,
              cleanup_reason: 'merged',
            },
          },
        ],
      },
    ]
    mockApi({ '/api/worktrees': withCleanup, '/api/projects': [withCleanup[0].project] })
    wrap('/worktrees')

    expect(await screen.findByText(/Sugestões de limpeza/)).toBeInTheDocument()
    expect(screen.getAllByText('igual a api').length).toBeGreaterThanOrEqual(1)
    expect(screen.getAllByText('integrado em main').length).toBeGreaterThanOrEqual(1)

    fireEvent.click(screen.getByRole('button', { name: /Iguais/ }))
    expect(screen.getByRole('link', { name: /api-copia/ })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /api-merged/ })).toBeNull()
  })

  it('remove todos os worktrees indicados nas sugestões de limpeza', async () => {
    const deletes: Array<Record<string, unknown>> = []
    const withCleanup: ProjectWorktrees[] = [
      {
        ...data[0],
        worktrees: [
          data[0].worktrees[0],
          {
            ...wt,
            path: '/w/api-copia',
            branch: 'feat/copia',
            main: false,
            cards: [],
            sessions: [],
            git_summary: { dirty: false, changes: 0, base: 'main', ahead: 0, behind: 0, merged_in_base: true, cleanup_reason: 'duplicate', duplicate_of: 'api' },
          },
          {
            ...wt,
            path: '/w/api-merged',
            branch: 'feat/merged',
            main: false,
            cards: [],
            sessions: [],
            git_summary: { dirty: false, changes: 0, base: 'main', ahead: 0, behind: 0, merged_in_base: true, cleanup_reason: 'merged' },
          },
        ],
      },
    ]
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if (url === '/api/worktrees' && init?.method === 'DELETE') {
        deletes.push(JSON.parse(String(init.body)))
        return new Response(JSON.stringify({ removed: true, branch_deleted: false, branch_kept_reason: '' }), { status: 200 })
      }
      if (url === '/api/worktrees') return new Response(JSON.stringify(withCleanup), { status: 200 })
      if (url === '/api/projects') return new Response(JSON.stringify([withCleanup[0].project]), { status: 200 })
      return new Response('{}', { status: 404 })
    }))
    wrap('/worktrees')

    fireEvent.click(await screen.findByRole('button', { name: 'Remover todos indicados (2)' }))
    expect(screen.getByText('2 worktrees selecionados')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar remoção (2)' }))

    await waitFor(() => expect(deletes).toHaveLength(2))
    expect(deletes).toEqual([
      { project: 1, path: '/w/api-copia', force: false, delete_branch: false },
      { project: 1, path: '/w/api-merged', force: false, delete_branch: false },
    ])
    expect(await screen.findByRole('status')).toHaveTextContent('2 worktrees removidos.')
  })

  it('modo Selecionar mostra checkboxes nos cards, permite Selecionar todos e forçar remoção em 409', async () => {
    const deletes: Array<Record<string, unknown>> = []
    const list: ProjectWorktrees[] = [
      {
        ...data[0],
        worktrees: [
          data[0].worktrees[0], // main -> não removível
          { ...wt, path: '/w/api-a', branch: 'feat/a', main: false, cards: [], sessions: [] },
          { ...wt, path: '/w/api-b', branch: 'feat/b', main: false, cards: [], sessions: [] },
        ],
      },
    ]
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
      if (url === '/api/worktrees' && init?.method === 'DELETE') {
        const body = JSON.parse(String(init.body)) as { path: string; force: boolean }
        deletes.push(body)
        if (body.path === '/w/api-b' && !body.force) {
          return new Response(JSON.stringify({ error: 'alterações pendentes', needs_confirm: true, files: [], total_files: 1, processes: [] }), { status: 409 })
        }
        return new Response(JSON.stringify({ removed: true, branch_deleted: true, branch_kept_reason: '' }), { status: 200 })
      }
      if (url === '/api/worktrees') return new Response(JSON.stringify(list), { status: 200 })
      if (url === '/api/projects') return new Response(JSON.stringify([list[0].project]), { status: 200 })
      return new Response('{}', { status: 404 })
    }))
    wrap('/worktrees')

    fireEvent.click(await screen.findByRole('button', { name: 'Selecionar' }))
    expect(screen.getByRole('checkbox', { name: 'Selecionar api' })).toBeDisabled()
    expect(screen.getByRole('checkbox', { name: 'Selecionar api-a' })).not.toBeChecked()

    fireEvent.click(screen.getByRole('button', { name: 'Selecionar todos (2)' }))
    expect(screen.getByRole('checkbox', { name: 'Selecionar api-a' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Selecionar api-b' })).toBeChecked()

    fireEvent.click(screen.getByLabelText('Também apagar branches integrados'))
    fireEvent.click(screen.getByRole('button', { name: 'Remover selecionados (2)' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar remoção (2)' }))

    expect(await screen.findByRole('button', { name: 'Forçar remoção (1)' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Forçar remoção (1)' }))

    await waitFor(() => expect(deletes).toHaveLength(3))
    expect(deletes[2]).toEqual({ project: 1, path: '/w/api-b', force: true, delete_branch: true })
  })
})
