import '@testing-library/jest-dom/vitest'
import { forwardRef, useImperativeHandle } from 'react'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation, useSearchParams } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { invalidateForKind } from '../api/useStream'
import type { TerminalHandle, TerminalViewProps } from '../ui/TerminalView'
import { KEY } from './terminals/gridStore'
import { resetDrafts } from './terminals/inputDrafts'
import { Terminals } from './Terminals'

// Terminal simulado: conta quantas vezes cada tile desenhou o terminal (o
// GridTile real redesenha o filho a cada render dele).
const renders: Record<string, number> = {}
vi.mock('../ui/LazyTerminalView', () => ({
  LazyTerminalView: forwardRef<TerminalHandle, TerminalViewProps>(function Fake(props, ref) {
    renders[props.id] = (renders[props.id] ?? 0) + 1
    useImperativeHandle(ref, () => ({ setReadonly() {}, fit() {}, reconnect() {}, holdFit() {}, releaseFit() {} }))
    return <div data-testid="tv" data-id={props.id} data-readonly={String(!!props.readonly)} data-active={String(!!props.active)}>{props.id}</div>
  }),
}))

const ago = (min: number) => new Date(Date.now() - min * 60000).toISOString()
const info = (o: object) => ({ id: 'a', card_key: 'NAC-1', agent: 'claude', origin: 'plataforma', title: '', pid: 1, started_at: new Date().toISOString(), ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 1, ...o })
const proj = (id: number, name: string, path: string, parent_id: number | null = null, kind = 'repo') => ({ id, name, path, capture: true, base_branch: 'main', parent_id, kind })

// loja tem filhos (web, adm); solo não tem.
const PROJECTS = [proj(1, 'loja', '/w/loja', null, 'group'), proj(2, 'web', '/w/loja/web', 1), proj(3, 'adm', '/w/loja/adm', 1), proj(4, 'solo', '/w/solo')]
const FAMILY = [
  info({ id: 't1', card_key: 'NAC-1', dir: '/w/loja', started_at: ago(1) }),
  info({ id: 't2', card_key: 'NAC-2', dir: '/w/loja/web', started_at: ago(2) }),
  info({ id: 't3', card_key: 'NAC-3', dir: '/w/solo', started_at: ago(3) }),
  info({ id: 't4', card_key: 'NAC-4', dir: '/outro', started_at: ago(4) }),
]

const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status })
const overview = (active: object[] = []) => ({ active, today: { per_agent: [] }, alerts: [], no_card: [], events: [] })
const NO_PLAN = { five_hour: null, seven_day: null, history: { five_hour: null, seven_day: null }, warn_pct: 80 }

// Responde por URL. extra[url] vence: um valor vira JSON com 200; uma função
// monta a resposta (estado mutável, erro HTTP, POST). Sem entrada, o resto
// da lista de terminais.
type Reply = (init?: RequestInit) => Response
function api(terms: object[], projects: object[] = [], cards: object[] = [], extra: Record<string, unknown> = {}) {
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    if (url in extra) {
      const v = extra[url]
      return typeof v === 'function' ? (v as Reply)(init) : json(v)
    }
    if (url === '/api/projects') return json(projects)
    if (url === '/api/cards') return json(cards)
    if (url === '/api/prompts' || url.startsWith('/api/memories')) return json([])
    if (url === '/api/overview') return json(overview())
    if (url === '/api/context/live') return json([])
    if (url === '/api/settings') return json({ context_warn_pcts: [60, 80] })
    if (url.startsWith('/api/plan-limits')) return json(NO_PLAN)
    return json(terms)
  })
  vi.stubGlobal('fetch', fetch)
  return fetch
}

// Sessão da overview e resumo do contexto ao vivo, com o "Onde parei" recente.
const sess = (id: string, pid: number, key: string | null, o: object = {}) => ({
  id, agent: 'claude', pid, started_at: ago(5), ended_at: null, pid_dead_at: null, effective_project_id: null, last_activity: '',
  card: key ? { key, title: key, project_id: 1, where_stopped: 'Parei no passo 3', where_stopped_at: new Date().toISOString() } : null,
  ...o,
})
const ctx = (id: string, pct: number, o: object = {}) => ({
  id, card_key: '', card_title: '', tokens: pct * 2000, window_tokens: 200000, pct, over80: pct > 80, rewrite: false, idle_over_ttl: false, ...o,
})
const planWindow = (pct: number) => ({ used_pct: pct, resets_at: new Date(Date.now() + 3600000).toISOString(), received_at: new Date().toISOString(), expired: false })

function Where() {
  return <output data-testid="where">{useLocation().search}</output>
}

function renderAt(path = '/terminals') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return { qc, ...render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[path]}><Terminals /><Where /></MemoryRouter></QueryClientProvider>) }
}

const tiles = () => Array.from(document.querySelectorAll<HTMLElement>('section[data-tile]'))
const tileIds = () => tiles().map((s) => s.getAttribute('data-tile'))
const tile = (id: string) => document.querySelector<HTMLElement>(`section[data-tile="${id}"]`)!
const saved = () => JSON.parse(localStorage.getItem(KEY) ?? 'null')
const tabList = () => screen.getByRole('tablist', { name: 'Projetos' })
// O diálogo do painel leva o rótulo do terminal ativo ("Claude Code · NAC-1").
const PANEL = /^Terminal Claude Code/
const findTabList = () => screen.findByRole('tablist', { name: 'Projetos' })
// Deixa as consultas e os efeitos assentarem antes de medir.
const settle = async () => { for (let i = 0; i < 5; i++) await act(() => new Promise((r) => setTimeout(r, 0))) }

beforeEach(() => {
  localStorage.clear()
  for (const k of Object.keys(renders)) delete renders[k]
})
afterEach(() => vi.unstubAllGlobals())

describe('Terminais em grade', () => {
  it('abas com contagem; a aba filtra; chips só em projeto com filhos; Geral lista os da raiz', async () => {
    api(FAMILY, PROJECTS)
    renderAt()
    expect(await within(await findTabList()).findByRole('tab', { name: 'loja 2' })).toBeInTheDocument()
    expect(within(tabList()).getByRole('tab', { name: 'Todos 4' })).toHaveAttribute('aria-selected', 'true')
    expect(within(tabList()).getByRole('tab', { name: 'solo 1' })).toBeInTheDocument()
    expect(within(tabList()).getAllByRole('tab')).toHaveLength(3)
    expect(tileIds()).toEqual(['t1', 't2', 't3', 't4'])
    expect(screen.queryByRole('group', { name: 'Subprojetos' })).toBeNull()

    fireEvent.click(within(tabList()).getByRole('tab', { name: 'loja 2' }))
    expect(tileIds()).toEqual(['t1', 't2'])
    const subs = screen.getByRole('group', { name: 'Subprojetos' })
    expect(within(subs).getAllByRole('button').map((b) => b.textContent)).toEqual(['Todos 2', 'Geral 1', 'web 1'])
    fireEvent.click(within(subs).getByRole('button', { name: 'Geral 1' }))
    expect(tileIds()).toEqual(['t1'])
    fireEvent.click(within(subs).getByRole('button', { name: 'web 1' }))
    expect(tileIds()).toEqual(['t2'])

    fireEvent.click(within(tabList()).getByRole('tab', { name: 'solo 1' }))
    expect(tileIds()).toEqual(['t3'])
    expect(screen.queryByRole('group', { name: 'Subprojetos' })).toBeNull()
    // Aba é estado da tela: não grava ?projeto= na URL.
    expect(screen.getByTestId('where')).not.toHaveTextContent('projeto')
    expect(saved().tab).toBe(4)
  })

  it('Simples/Detalhado e colunas regravam o layout salvo', async () => {
    api([info({ id: 'a' })])
    renderAt()
    await screen.findByText('plataforma')
    const modo = screen.getByRole('group', { name: 'Modo' })
    fireEvent.click(within(modo).getByRole('button', { name: 'Simples' }))
    expect(saved().simple).toBe(true)
    expect(screen.queryByText('plataforma')).toBeNull()
    fireEvent.click(within(modo).getByRole('button', { name: 'Detalhado' }))
    expect(saved().simple).toBe(false)
    expect(screen.getByText('plataforma')).toBeInTheDocument()

    const cols = screen.getByRole('group', { name: 'Colunas' })
    fireEvent.click(within(cols).getByRole('button', { name: '1 coluna' }))
    expect(saved().cols).toBe(1)
    expect(within(cols).getByRole('button', { name: '1 coluna' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('grade').style.gridTemplateColumns).toBe('repeat(1, minmax(0px, 1fr))')
  })

  it('filtro Ao vivo esconde os encerrados', async () => {
    api([info({ id: 'a' }), info({ id: 'b', card_key: 'NAC-2', ended_at: new Date().toISOString(), exit_code: 2, started_at: ago(1) })])
    renderAt()
    expect(await screen.findByText('encerrado (código 2)')).toBeInTheDocument()
    expect(tileIds()).toEqual(['a', 'b'])
    fireEvent.click(within(screen.getByRole('group', { name: 'Estado' })).getByRole('button', { name: 'Ao vivo' }))
    expect(tileIds()).toEqual(['a'])
    fireEvent.click(within(screen.getByRole('group', { name: 'Estado' })).getByRole('button', { name: 'Todos' }))
    expect(tileIds()).toEqual(['a', 'b'])
  })

  it('mostra o ícone do agente antes do nome no tile', async () => {
    api([info({ id: 'a' }), info({ id: 'b', agent: 'agy', card_key: 'NAC-2', started_at: ago(1) })])
    renderAt()
    await screen.findAllByTestId('tv')
    expect(tile('a').querySelector('[data-agent-icon="claude"]')).not.toBeNull()
    expect(tile('b').querySelector('[data-agent-icon="agy"]')).not.toBeNull()
  })

  it('Restaurar layout volta ordem e tamanhos ao padrão', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: ['b', 'a'], sizes: { a: { span: 2, h: 500 } }, cols: 3, simple: false, tab: 'all', sub: 'all' }))
    api([info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) })])
    renderAt()
    await screen.findAllByTestId('tv')
    expect(tileIds()).toEqual(['b', 'a'])
    expect(tile('a').style.gridColumn).toBe('span 2')
    fireEvent.click(screen.getByRole('button', { name: 'Restaurar layout' }))
    expect(tileIds()).toEqual(['a', 'b'])
    expect(tile('a').style.gridColumn).toBe('span 1')
    expect(tile('a').style.height).toBe('360px')
    expect(saved().order).toEqual(['a', 'b'])
    expect(saved().sizes).toEqual({})
  })

  it('arrastar A para depois de B muda a ordem na tela e no layout salvo', async () => {
    api([info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) }), info({ id: 'c', card_key: 'NAC-3', started_at: ago(3) })])
    renderAt()
    await screen.findAllByTestId('tv')
    expect(tileIds()).toEqual(['a', 'b', 'c'])
    const b = tile('b')
    vi.spyOn(b, 'getBoundingClientRect').mockReturnValue({ left: 0, width: 400, top: 0, height: 360, right: 400, bottom: 360, x: 0, y: 0, toJSON() {} })
    const at = (type: string, x: number) => {
      const e = new Event(type, { bubbles: true, cancelable: true })
      Object.defineProperty(e, 'clientX', { value: x })
      fireEvent(b, e)
    }
    fireEvent.dragStart(within(tile('a')).getByTestId('tile-header'))
    at('dragover', 300)
    expect(tile('b').style.boxShadow).toContain('inset -4px')
    at('drop', 300)
    fireEvent.dragEnd(within(tile('a')).getByTestId('tile-header'))
    expect(tileIds()).toEqual(['b', 'a', 'c'])
    expect(saved().order).toEqual(['b', 'a', 'c'])
    expect(tile('b').style.boxShadow).toBe('')
  })

  it('?id=X abre na aba Todos com X em foco e ocupando a linha toda, mesmo com aba salva e filtro global', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: [], sizes: {}, cols: 3, simple: false, tab: 4, sub: 'all' }))
    api(FAMILY, PROJECTS)
    renderAt('/terminals?id=t1&projeto=4')
    await waitFor(() => expect(tile('t1').style.gridColumn).toBe('span 3'))
    await within(tabList()).findByRole('tab', { name: 'loja 2' })
    expect(within(tabList()).getByRole('tab', { name: 'Todos 4' })).toHaveAttribute('aria-selected', 'true')
    expect(tileIds()).toEqual(['t1', 't2', 't3', 't4'])
    expect(within(tile('t1')).getByTestId('tv')).toHaveAttribute('data-active', 'true')
    expect(within(tile('t2')).getByTestId('tv')).toHaveAttribute('data-active', 'false')
  })

  it('?id=X rola até o tile já ampliado', async () => {
    const seen: string[] = []
    const spy = vi.fn(function (this: HTMLElement) { seen.push(`${this.getAttribute('data-tile')}:${this.style.gridColumn}`) })
    Object.defineProperty(Element.prototype, 'scrollIntoView', { value: spy, configurable: true, writable: true })
    try {
      api(FAMILY, PROJECTS)
      renderAt('/terminals?id=t3')
      await waitFor(() => expect(spy).toHaveBeenCalledOnce())
      expect(seen).toEqual(['t3:span 3'])
    } finally {
      delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
    }
  })

  it('?id=X que chega numa recarga da lista ainda abre em foco e na linha toda', async () => {
    let terms: object[] = [info({ id: 'a' })]
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(terms), { status: 200 })))
    const { qc } = renderAt('/terminals?id=novo')
    await screen.findByTestId('tv')
    terms = [info({ id: 'novo', card_key: 'NAC-9' }), info({ id: 'a', started_at: ago(1) })]
    await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
    await waitFor(() => expect(tile('novo').style.gridColumn).toBe('span 3'))
    expect(within(tile('novo')).getByTestId('tv')).toHaveAttribute('data-active', 'true')
  })

  it('?id=inexistente avisa que o terminal não existe mais e a grade continua', async () => {
    api([info({ id: 'a' })])
    renderAt('/terminals?id=sumiu')
    expect(await screen.findByText('Este terminal não existe mais (encerrado e removido).')).toBeInTheDocument()
    expect(tileIds()).toEqual(['a'])
  })

  it('com o filtro global de projeto e sem id, abre na aba do projeto', async () => {
    api(FAMILY, PROJECTS)
    renderAt('/terminals?projeto=4')
    await waitFor(() => expect(within(tabList()).getByRole('tab', { name: 'solo 1' })).toHaveAttribute('aria-selected', 'true'))
    expect(tileIds()).toEqual(['t3'])
  })

  it('filtro global num subprojeto abre na aba do pai com o chip dele', async () => {
    api(FAMILY, PROJECTS)
    renderAt('/terminals?projeto=2')
    await waitFor(() => expect(within(tabList()).getByRole('tab', { name: 'loja 2' })).toHaveAttribute('aria-selected', 'true'))
    expect(within(screen.getByRole('group', { name: 'Subprojetos' })).getByRole('button', { name: 'web 1' })).toHaveAttribute('aria-pressed', 'true')
    expect(tileIds()).toEqual(['t2'])
  })

  it('filtro global num projeto sem terminais mostra Todos, com a etiqueta achada pelo diretório', async () => {
    api([info({ id: 'a', card_key: 'NAC-1', dir: '/w/site/sub' }), info({ id: 'b', card_key: 'NAC-2', dir: '/outro' })],
      [proj(1, 'api', '/w/api'), proj(2, 'site', '/w/site')])
    renderAt('/terminals?projeto=1')
    expect(await within(await findTabList()).findByRole('tab', { name: 'site 1' })).toBeInTheDocument()
    expect(within(tabList()).getByRole('tab', { name: 'Todos 2' })).toHaveAttribute('aria-selected', 'true')
    expect(within(tile('a')).getByText('site')).toBeInTheDocument()
    expect(within(tile('b')).getByText('Sem projeto')).toBeInTheDocument()
  })

  it('terminal com card usa o projeto do card, não o diretório', async () => {
    api([info({ id: 'a', card_key: 'NAC-1', dir: '/fora/de/tudo' })],
      [proj(1, 'api', '/w/api'), proj(2, 'site', '/w/site')],
      [{ id: 5, key: 'NAC-1', title: 'x', project_id: 2, column: 'backlog', totals: { cost_usd: 0, unpriced: false }, readiness: { met: 0, total: 5, ready: false }, signal: '', signal_since: null }])
    renderAt()
    expect(await within(await findTabList()).findByRole('tab', { name: 'site 1' })).toBeInTheDocument()
    expect(within(tile('a')).getByText('site')).toBeInTheDocument()
    expect(screen.queryByText('Sem projeto')).toBeNull()
  })

  it('terminal de nobre run e terminal da plataforma abrem ambos só assistindo', async () => {
    api([info({ id: 'r', origin: 'nobre run' }), info({ id: 'p', card_key: 'NAC-2', origin: 'plataforma' })])
    renderAt()
    const tvs = await screen.findAllByTestId('tv')
    expect(tvs).toHaveLength(2)
    for (const tv of tvs) expect(tv).toHaveAttribute('data-readonly', 'true')
  })

  it('com 12 terminais vivos, 9 tiles ligados e 3 em pausa', async () => {
    api(Array.from({ length: 12 }, (_, i) => info({ id: `t${i}`, card_key: `NAC-${i}`, started_at: ago(i) })))
    renderAt()
    await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(9))
    expect(screen.getAllByRole('button', { name: 'Em pausa. Clique para ligar.' })).toHaveLength(3)
    expect(tiles()).toHaveLength(12)
  })

  it('clicar num tile em pausa liga ele', async () => {
    api(Array.from({ length: 10 }, (_, i) => info({ id: `t${i}`, card_key: `NAC-${i}`, started_at: ago(i) })))
    renderAt()
    await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(9))
    fireEvent.click(within(tile('t9')).getByRole('button', { name: 'Em pausa. Clique para ligar.' }))
    expect(within(tile('t9')).getByTestId('tv')).toBeInTheDocument()
    expect(screen.getAllByTestId('tv')).toHaveLength(9)
  })

  it('tile ligado continua mostrando o terminal quando ele encerra na recarga da lista', async () => {
    let terms: object[] = [info({ id: 'a' }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })]
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(terms), { status: 200 })))
    const { qc } = renderAt()
    await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(2))
    terms = [info({ id: 'a', ended_at: new Date().toISOString(), exit_code: 0 }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })]
    await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
    await within(tile('a')).findByText('encerrado (código 0)')
    expect(within(tile('a')).getByTestId('tv')).toBeInTheDocument()
    expect(within(tile('a')).queryByRole('button', { name: 'Em pausa. Clique para ligar.' })).toBeNull()
  })

  it('terminal já encerrado ao abrir começa em pausa e liga com o clique', async () => {
    api([info({ id: 'a' }), info({ id: 'b', card_key: 'NAC-2', ended_at: new Date().toISOString(), exit_code: 1, started_at: ago(1) })])
    renderAt()
    await waitFor(() => expect(within(tile('a')).getByTestId('tv')).toBeInTheDocument())
    expect(within(tile('b')).queryByTestId('tv')).toBeNull()
    fireEvent.click(within(tile('b')).getByRole('button', { name: 'Em pausa. Clique para ligar.' }))
    expect(within(tile('b')).getByTestId('tv')).toBeInTheDocument()
  })

  it('terminal que encerra com o tile em pausa continua em pausa', async () => {
    const many = (endT9: boolean) => Array.from({ length: 10 }, (_, i) => info({
      id: `t${i}`, card_key: `NAC-${i}`, started_at: ago(i), ...(endT9 && i === 9 ? { ended_at: new Date().toISOString(), exit_code: 0 } : {}),
    }))
    let terms = many(false)
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(terms), { status: 200 })))
    const { qc } = renderAt()
    await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(9))
    expect(within(tile('t9')).queryByTestId('tv')).toBeNull()
    terms = many(true)
    await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
    await within(tile('t9')).findByText('encerrado (código 0)')
    expect(within(tile('t9')).queryByTestId('tv')).toBeNull()
    expect(within(tile('t9')).getByRole('button', { name: 'Em pausa. Clique para ligar.' })).toBeInTheDocument()
  })

  it('interagir num tile não redesenha o outro', async () => {
    api([info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) })])
    renderAt()
    await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(2))
    await settle()
    // O primeiro clique leva o foco para A; o segundo é a interação medida.
    fireEvent.click(within(tile('a')).getByRole('button', { name: 'Aumentar terminal' }))
    await settle()
    const b = renders.b, a = renders.a
    fireEvent.click(within(tile('a')).getByRole('button', { name: 'Aumentar terminal' }))
    await settle()
    expect(tile('a').style.gridColumn).toBe('span 3')
    expect(renders.a).toBeGreaterThan(a)
    expect(renders.b).toBe(b)
  })

  it('o card e o projeto do tile vêm da sessão casada; sem sessão, do terminal', async () => {
    api([
      info({ id: 'a', pid: 101, card_key: '', dir: '/outro', started_at: ago(1) }),
      info({ id: 'b', pid: 102, card_key: 'NAC-2', started_at: ago(2) }),
      info({ id: 'c', pid: 103, card_key: 'NAC-3', started_at: ago(3) }),
    ], PROJECTS, [], {
      '/api/overview': overview([sess('sa', 101, 'NAC-9', { effective_project_id: 4 }), sess('sb', 102, null)]),
    })
    renderAt()
    expect(await within(await findTabList()).findByRole('tab', { name: 'solo 1' })).toBeInTheDocument()
    expect(within(tile('a')).getByRole('link', { name: 'NAC-9' })).toBeInTheDocument()
    expect(within(tile('a')).getByText('solo')).toBeInTheDocument()
    expect(within(tile('b')).getByText('sem card')).toBeInTheDocument()
    expect(within(tile('b')).queryByRole('link')).toBeNull()
    expect(within(tile('c')).getByRole('link', { name: 'NAC-3' })).toBeInTheDocument()
  })

  it('aba salva à qual só o projeto da sessão leva: espera a overview antes de cair em Todos', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: [], sizes: {}, cols: 3, simple: false, tab: 4, sub: 'all' }))
    let release: (r: Response) => void = () => {}
    const gate = new Promise<Response>((r) => { release = r })
    api([info({ id: 'a', pid: 101, card_key: '', dir: '/outro', started_at: ago(1) })], PROJECTS, [], { '/api/overview': () => gate })
    renderAt()
    await findTabList()
    await settle()
    // Lista, projetos e cards chegaram; a overview não: vale a aba salva.
    expect(within(tabList()).getByRole('tab', { name: 'Todos 1' })).not.toHaveAttribute('aria-selected', 'true')
    expect(tileIds()).toEqual([])
    expect(saved().tab).toBe(4)
    await act(async () => { release(json(overview([sess('sa', 101, 'NAC-9', { effective_project_id: 4 })]))) })
    expect(await within(tabList()).findByRole('tab', { name: 'solo 1' })).toHaveAttribute('aria-selected', 'true')
    expect(tileIds()).toEqual(['a'])
  })

  it('overview com erro 500 não segura a grade: a aba salva sem terminal cai em Todos', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: [], sizes: {}, cols: 3, simple: false, tab: 4, sub: 'all' }))
    api([info({ id: 'a', pid: 101, card_key: '', dir: '/outro', started_at: ago(1) })], PROJECTS, [], {
      '/api/overview': () => json({ error: 'falhou' }, 500),
    })
    renderAt()
    await findTabList()
    await settle()
    expect(within(tabList()).getByRole('tab', { name: 'Todos 1' })).toHaveAttribute('aria-selected', 'true')
    expect(tileIds()).toEqual(['a'])
    expect(screen.getAllByTestId('tv')).toHaveLength(1)
  })

  it('o contexto vai ao tile da sessão certa e o traço usa o limite das configurações', async () => {
    api([
      info({ id: 'a', pid: 101, card_key: 'NAC-1', started_at: ago(1) }),
      info({ id: 'b', pid: 102, card_key: 'NAC-2', started_at: ago(2) }),
      info({ id: 'c', pid: 103, card_key: 'NAC-3', started_at: ago(3) }),
    ], [], [], {
      '/api/overview': overview([sess('sa', 101, 'NAC-1'), sess('sb', 102, 'NAC-2')]),
      '/api/context/live': [ctx('sa', 62), ctx('sb', 84)],
      '/api/settings': { context_warn_pcts: [50, 70] },
    })
    renderAt()
    await waitFor(() => expect(within(tile('a')).getByText('Contexto 62%')).toBeInTheDocument())
    await waitFor(() => expect(within(tile('a')).getByTestId('ctx-limit')).toHaveAttribute('title', 'Limite configurado 70%'))
    expect(within(tile('b')).getByText('Contexto 84%')).toBeInTheDocument()
    expect(within(tile('c')).queryByTestId('ctx-strip')).toBeNull()
  })

  it('um evento sessions que não muda os valores de um tile não o redesenha', async () => {
    // Objetos criados uma vez: o "Onde parei" de cada sessão não muda entre as leituras.
    const sa = sess('sa', 101, 'NAC-1'), sb = sess('sb', 102, 'NAC-2'), sx = sess('sx', 999, null)
    let active: object[] = [sa, sb, sx]
    let live: object[] = [ctx('sa', 62), ctx('sb', 40)]
    const fetch = api([
      info({ id: 'a', pid: 101, card_key: 'NAC-1', started_at: ago(1) }),
      info({ id: 'b', pid: 102, card_key: 'NAC-2', started_at: ago(2) }),
    ], [], [], {
      '/api/overview': () => json(overview(active)),
      '/api/context/live': () => json(live),
    })
    const overviewReads = () => fetch.mock.calls.filter(([u]) => u === '/api/overview').length
    const { qc } = renderAt()
    await waitFor(() => expect(within(tile('a')).getByText('Contexto 62%')).toBeInTheDocument())
    await settle()
    const a = renders.a, b = renders.b

    // (1) Só muda o que não chega aos tiles: a página relê, os tiles ficam.
    active = [{ ...sa, last_activity: ago(0), last_event_at: ago(0) }, sb, sx]
    live = [ctx('sa', 62), ctx('sb', 40), ctx('sx', 10)]
    const before = overviewReads()
    await act(async () => { invalidateForKind(qc, 'sessions') })
    await settle()
    expect(overviewReads()).toBeGreaterThan(before)
    expect(renders.a).toBe(a)
    expect(renders.b).toBe(b)

    // (2) O contexto de A muda: só A redesenha.
    live = [ctx('sa', 71), ctx('sb', 40), ctx('sx', 10)]
    await act(async () => { invalidateForKind(qc, 'sessions') })
    await settle()
    expect(within(tile('a')).getByText('Contexto 71%')).toBeInTheDocument()
    expect(renders.a).toBeGreaterThan(a)
    expect(renders.b).toBe(b)
  })

  it('faixa do plano sob o cabeçalho, antes das abas; no Simples vira um chip', async () => {
    api([info({ id: 'a' })], [], [], { '/api/plan-limits?hours=24': { ...NO_PLAN, five_hour: planWindow(62), seven_day: planWindow(41) } })
    renderAt()
    const strip = await screen.findByRole('region', { name: 'Uso do plano' })
    expect(strip.compareDocumentPosition(tabList()) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    fireEvent.click(within(screen.getByRole('group', { name: 'Modo' })).getByRole('button', { name: 'Simples' }))
    expect(within(screen.getByRole('region', { name: 'Uso do plano' })).getByText('Claude 5 h 62% · sem 41%')).toBeInTheDocument()
  })

  it('trocar de aba de projeto muda a faixa do plano para a conta daquele projeto', async () => {
    const projs = [proj(1, 'nobretech', '/w/nobretech'), proj(2, 'bravonix', '/w/bravonix')]
    const terms = [info({ id: 't1', dir: '/w/nobretech' }), info({ id: 't2', dir: '/w/bravonix' })]
    api(terms, projs, [], {
      '/api/plan-limits?hours=24': {
        ...NO_PLAN,
        five_hour: planWindow(85),
        seven_day: planWindow(92),
        account: 'nobretech',
        accounts: [
          { name: 'nobretech', default: true, five_hour: planWindow(85), seven_day: planWindow(92), history: { five_hour: null, seven_day: null } },
          { name: 'bravonix', default: false, five_hour: planWindow(12), seven_day: planWindow(5), history: { five_hour: null, seven_day: null } },
        ],
      },
      '/api/plan-limits?hours=24&project=2': {
        ...NO_PLAN,
        five_hour: planWindow(12),
        seven_day: planWindow(5),
        account: 'bravonix',
        accounts: [
          { name: 'bravonix', default: false, five_hour: planWindow(12), seven_day: planWindow(5), history: { five_hour: null, seven_day: null } },
        ],
      },
    })
    renderAt()
    const strip = await screen.findByRole('region', { name: 'Uso do plano' })
    expect(within(strip).getByText('Claude · nobretech')).toBeInTheDocument()
    expect(within(strip).getByText('Claude · bravonix')).toBeInTheDocument()

    fireEvent.click(within(tabList()).getByRole('tab', { name: 'bravonix 1' }))
    await waitFor(() => expect(within(screen.getByRole('region', { name: 'Uso do plano' })).queryByText('Claude · nobretech')).toBeNull())
    expect(within(screen.getByRole('region', { name: 'Uso do plano' })).getByText('Claude · bravonix')).toBeInTheDocument()
    expect(screen.getByRole('meter', { name: 'Sessão de 5 h: 12% usado' })).toBeInTheDocument()
  })

  it('trocar o projeto no filtro global enquanto está em Terminais muda a aba e a faixa do plano', async () => {
    const projs = [proj(1, 'nobretech', '/w/nobretech'), proj(2, 'bravonix', '/w/bravonix')]
    const terms = [info({ id: 't1', dir: '/w/nobretech' }), info({ id: 't2', dir: '/w/bravonix' })]
    api(terms, projs, [], {
      '/api/plan-limits?hours=24': {
        ...NO_PLAN,
        five_hour: planWindow(85),
        account: 'nobretech',
        accounts: [
          { name: 'nobretech', default: true, five_hour: planWindow(85), seven_day: null, history: { five_hour: null, seven_day: null } },
          { name: 'bravonix', default: false, five_hour: planWindow(12), seven_day: null, history: { five_hour: null, seven_day: null } },
        ],
      },
      '/api/plan-limits?hours=24&project=2': {
        ...NO_PLAN,
        five_hour: planWindow(12),
        account: 'bravonix',
        accounts: [
          { name: 'bravonix', default: false, five_hour: planWindow(12), seven_day: null, history: { five_hour: null, seven_day: null } },
        ],
      },
    })
    function SidebarSelect() {
      const [, setParams] = useSearchParams()
      return <button type="button" onClick={() => setParams({ projeto: '2' })}>Escolher bravonix</button>
    }
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/terminals']}><SidebarSelect /><Terminals /></MemoryRouter></QueryClientProvider>)
    await screen.findByText('Claude · nobretech')
    fireEvent.click(screen.getByRole('button', { name: 'Escolher bravonix' }))
    await waitFor(() => expect(within(tabList()).getByRole('tab', { name: 'bravonix 1' })).toHaveAttribute('aria-selected', 'true'))
    await waitFor(() => expect(within(screen.getByRole('region', { name: 'Uso do plano' })).queryByText('Claude · nobretech')).toBeNull())
    expect(within(screen.getByRole('region', { name: 'Uso do plano' })).getByText('Claude · bravonix')).toBeInTheDocument()
  })

  it('sem dado do plano não há faixa', async () => {
    api([info({ id: 'a' })])
    renderAt()
    await screen.findByTestId('tv')
    await settle()
    expect(screen.queryByRole('region', { name: 'Uso do plano' })).toBeNull()
  })

  it('Limpar e continuar abre o agente novo no início da grade, em foco; o antigo fica sem card no mesmo projeto', async () => {
    const seen: string[] = []
    const spy = vi.fn(function (this: HTMLElement) { seen.push(this.getAttribute('data-tile') ?? '') })
    Object.defineProperty(Element.prototype, 'scrollIntoView', { value: spy, configurable: true, writable: true })
    try {
      const a = info({ id: 'a', pid: 101, card_key: 'NAC-1', dir: '/w/solo', started_at: ago(2) })
      const novo = info({ id: 'novo', pid: 201, card_key: 'NAC-1', started_at: ago(0) })
      let terms: object[] = [a]
      let active: object[] = [sess('sa', 101, 'NAC-1', { effective_project_id: 4 })]
      let posted: unknown = null
      api([], PROJECTS, [], {
        '/api/terminals': () => json(terms),
        '/api/overview': () => json(overview(active)),
        '/api/context/live': [ctx('sa', 84)],
        '/api/sessions/sa/restart-clean': (init?: RequestInit) => {
          posted = JSON.parse(String(init?.body))
          terms = [novo, a]
          active = [sess('sa', 101, null, { effective_project_id: 4 }), sess('sn', 201, 'NAC-1', { effective_project_id: 4 })]
          return json({ ok: true, terminal_id: 'novo' })
        },
      })
      renderAt()
      const warning = await waitFor(() => within(tile('a')).getByTestId('ctx-warning'))
      fireEvent.click(within(warning).getByRole('button', { name: 'Limpar e continuar' }))
      const panel = within(tile('a')).getByRole('region', { name: 'Recomeçar limpo' })
      fireEvent.click(within(panel).getByRole('button', { name: 'Limpar e continuar' }))

      await waitFor(() => expect(tileIds()).toEqual(['novo', 'a']))
      await waitFor(() => expect(within(tile('novo')).getByTestId('tv')).toHaveAttribute('data-active', 'true'))
      await waitFor(() => expect(seen).toContain('novo'))
      await waitFor(() => expect(within(tile('a')).getByText('sem card')).toBeInTheDocument())
      expect(within(tile('a')).getByText('Contexto limpo. O agente novo abriu em outro terminal.')).toBeInTheDocument()
      expect(posted).toEqual({ mode: 'background' })
      fireEvent.click(within(tabList()).getByRole('tab', { name: 'solo 2' }))
      expect(tileIds()).toEqual(['novo', 'a'])
    } finally {
      delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
    }
  })

  // Review Focus 2: nenhuma dessas respostas derruba a grade; ela só fica sem medidor e sem faixa.
  const fail = () => json({ error: 'falhou' }, 500)
  it.each([
    ['tipo trocado no topo', { '/api/overview': [], '/api/context/live': {}, '/api/settings': [], '/api/plan-limits?hours=24': [] }],
    ['erro 500', { '/api/overview': fail, '/api/context/live': fail, '/api/settings': fail, '/api/plan-limits?hours=24': fail }],
    ['tipo trocado por dentro', {
      '/api/overview': { active: {}, today: { per_agent: {} } },
      '/api/context/live': { rows: [] },
      '/api/settings': { context_warn_pcts: {} },
      '/api/plan-limits?hours=24': { five_hour: [], seven_day: 'x', warn_pct: 'y' },
    }],
  ])('respostas malformadas (%s) deixam a grade usável, sem medidor e sem faixa', async (_name, extra) => {
    api([
      info({ id: 'a', pid: 101, card_key: 'NAC-1', started_at: ago(1) }),
      info({ id: 'b', pid: 102, card_key: 'NAC-2', started_at: ago(2) }),
    ], [], [], extra)
    renderAt()
    await waitFor(() => expect(within(tile('a')).getByRole('link', { name: 'NAC-1' })).toBeInTheDocument())
    await settle()
    expect(within(tile('b')).getByRole('link', { name: 'NAC-2' })).toBeInTheDocument()
    expect(screen.getAllByTestId('tv')).toHaveLength(2)
    expect(screen.queryByTestId('ctx-strip')).toBeNull()
    expect(screen.queryByRole('region', { name: 'Uso do plano' })).toBeNull()
  })

  it('o botão Buscar abre a paleta; Esc fecha', async () => {
    api([info({ id: 'a' })])
    renderAt()
    await screen.findByText('plataforma')
    expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /Buscar/ }))
    const dlg = await screen.findByRole('dialog', { name: 'Buscar' })
    fireEvent.keyDown(dlg, { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
  })

  it('Ctrl+K em window abre a paleta e impede o padrão do navegador', async () => {
    api([info({ id: 'a' })])
    renderAt()
    await screen.findByText('plataforma')
    const ev = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })
    act(() => { window.dispatchEvent(ev) })
    expect(ev.defaultPrevented).toBe(true)
    expect(await screen.findByRole('dialog', { name: 'Buscar' })).toBeInTheDocument()
  })

  it('Ctrl+K com o foco dentro de um terminal em modo Interagir não abre nem impede o padrão', async () => {
    api([info({ id: 'a' })])
    renderAt()
    await screen.findByText('plataforma')
    const wrap = document.createElement('div')
    wrap.setAttribute('data-interactive', '1')
    const inner = document.createElement('textarea')
    wrap.appendChild(inner)
    document.body.appendChild(wrap)
    inner.focus()
    const ev = new KeyboardEvent('keydown', { key: 'K', metaKey: true, bubbles: true, cancelable: true })
    act(() => { inner.dispatchEvent(ev) })
    expect(ev.defaultPrevented).toBe(false)
    expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
    wrap.remove()
  })

  it('abrir e fechar a paleta não redesenha os tiles', async () => {
    api([info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) })])
    renderAt()
    await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(2))
    await settle()
    const a = renders.a, b = renders.b
    fireEvent.click(screen.getByRole('button', { name: /Buscar/ }))
    await screen.findByRole('dialog', { name: 'Buscar' })
    await settle()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await settle()
    expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
    expect(renders.a).toBe(a)
    expect(renders.b).toBe(b)
  })

  it('a paleta insere no terminal em foco, com o agente e o card no cabeçalho', async () => {
    api([info({ id: 'a', agent: 'claude', card_key: 'NAC-1' })], PROJECTS)
    renderAt()
    await screen.findByText('plataforma')
    fireEvent.click(within(tile('a')).getByRole('button', { name: 'Aumentar terminal' }))
    fireEvent.click(screen.getByRole('button', { name: /Buscar/ }))
    await screen.findByRole('dialog', { name: 'Buscar' })
    expect(screen.getByText('Inserir em: Claude Code · NAC-1')).toBeInTheDocument()
  })

  describe('painel grande', () => {
    const openPanel = async (id = 'a') => {
      fireEvent.click(within(tile(id)).getByRole('button', { name: 'Abrir em painel' }))
      return screen.findByRole('dialog', { name: PANEL })
    }
    const ctrlK = () => act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })) })

    it('Abrir mostra o painel e deixa o terminal selecionado; nenhum tile fica ligado', async () => {
      api([info({ id: 'a' }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })])
      renderAt()
      await screen.findAllByTestId('tv')
      await openPanel()
      expect(tiles()).toHaveLength(2)
      expect(screen.getAllByRole('button', { name: 'Em pausa. Clique para ligar.' })).toHaveLength(2)
      expect(within(tile('a')).queryByTestId('tv')).toBeNull()
    })

    it('Fechar tira o painel, os tiles voltam e o mesmo tile segue selecionado', async () => {
      api([info({ id: 'a' }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })])
      renderAt()
      await screen.findAllByTestId('tv')
      const dlg = await openPanel()
      fireEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
      expect(screen.queryByRole('dialog', { name: PANEL })).toBeNull()
      await waitFor(() => expect(within(tile('a')).getByTestId('tv')).toHaveAttribute('data-active', 'true'))
      expect(within(tile('b')).getByTestId('tv')).toHaveAttribute('data-active', 'false')
    })

    it('o texto digitado na barra do painel aparece na barra do tile depois de fechar', async () => {
      api([info({ id: 'a' })])
      renderAt()
      await screen.findByTestId('tv')
      const dlg = await openPanel()
      fireEvent.change(within(dlg).getByRole('textbox', { name: /Enviar ao agente/ }), { target: { value: 'oi painel' } })
      fireEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
      await waitFor(() => expect(within(tile('a')).getByRole('textbox', { name: /Enviar ao agente/ })).toHaveValue('oi painel'))
    })

    it('depois de fechar, Ctrl+K insere no mesmo terminal', async () => {
      resetDrafts() // o rascunho de outro teste não entra na conta
      const CARD = { id: 9, key: 'NAC-9', title: 'Tela de login', project_id: 1, column: 'backlog', updated_at: ago(1) }
      api([info({ id: 'a', agent: 'claude', card_key: 'NAC-1' })], [], [CARD])
      renderAt()
      await screen.findByTestId('tv')
      const dlg = await openPanel()
      fireEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
      await waitFor(() => expect(within(tile('a')).getByRole('textbox', { name: /Enviar ao agente/ })).toBeInTheDocument())
      ctrlK()
      const pal = await screen.findByRole('dialog', { name: 'Buscar' })
      expect(screen.getByText('Inserir em: Claude Code · NAC-1')).toBeInTheDocument()
      fireEvent.click(await within(pal).findByRole('button', { name: /NAC-9 · Tela de login/ }))
      expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
      await waitFor(() => expect(within(tile('a')).getByRole('textbox', { name: /Enviar ao agente/ })).toHaveValue('NAC-9 · Tela de login'))
    })

    it('com o painel aberto, Ctrl+K insere no terminal do painel', async () => {
      api([info({ id: 'a', agent: 'claude', card_key: 'NAC-1' }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })])
      renderAt()
      await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(2))
      fireEvent.click(within(tile('b')).getByRole('button', { name: 'Aumentar terminal' })) // b em foco
      await openPanel('a')
      ctrlK()
      await screen.findByRole('dialog', { name: 'Buscar' })
      expect(screen.getByText('Inserir em: Claude Code · NAC-1')).toBeInTheDocument()
    })

    it('clicar no fundo escurecido fecha o painel', async () => {
      api([info({ id: 'a' })])
      renderAt()
      await screen.findByTestId('tv')
      await openPanel()
      fireEvent.click(screen.getByTestId('painel-fundo'))
      expect(screen.queryByRole('dialog', { name: PANEL })).toBeNull()
    })

    it('o terminal ativo some da lista (fechado em outro lugar): ativa o vizinho; sem nenhum, fecha', async () => {
      let terms: object[] = [info({ id: 'a' }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })]
      // O painel também lê prompts e memórias: só /api/terminals devolve a lista.
      vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url === '/api/terminals' ? terms : []), { status: 200 })))
      const { qc } = renderAt()
      await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(2))
      const dlg = await openPanel()
      terms = [info({ id: 'b', card_key: 'NAC-2', started_at: ago(1) })]
      await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
      await waitFor(() => expect(screen.getByRole('dialog', { name: 'Terminal Claude Code · NAC-2' })).toBe(dlg))
      terms = []
      await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
      await waitFor(() => expect(screen.queryByRole('dialog', { name: PANEL })).toBeNull())
    })

    it('Abrir mostra uma aba por terminal da grade', async () => {
      api([info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) }), info({ id: 'c', card_key: 'NAC-3', title: 'Tela de login', started_at: ago(3) })])
      renderAt()
      await waitFor(() => expect(screen.getAllByTestId('tv')).toHaveLength(3))
      const dlg = await openPanel('b')
      const strip = within(dlg).getByRole('tablist', { name: 'Terminais' })
      const tabs = within(strip).getAllByRole('tab')
      expect(tabs.map((x) => x.textContent)).toEqual(['Claude Code · NAC-1', 'Claude Code · NAC-2', 'Tela de login'])
      expect(tabs.map((x) => x.getAttribute('aria-selected'))).toEqual(['false', 'true', 'false'])
      fireEvent.click(tabs[2])
      expect(await screen.findByRole('dialog', { name: 'Terminal Tela de login' })).toBe(dlg)
      expect(within(dlg).getByTestId('tv')).toHaveAttribute('data-id', 'c')
    })

    it('fechar a aba ativa ativa a da direita; a última fecha o painel', async () => {
      let terms: object[] = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', ended_at: ago(0), exit_code: 0, started_at: ago(2) })]
      const fn = vi.fn(async (url: string, init?: RequestInit) => {
        if (init?.method === 'DELETE') {
          const id = decodeURIComponent(url.split('/')[3].split('?')[0])
          terms = terms.filter((t) => (t as { id: string }).id !== id)
          return new Response(null, { status: 204 })
        }
        return new Response(JSON.stringify(url === '/api/terminals' ? terms : []), { status: 200 })
      })
      vi.stubGlobal('fetch', fn)
      renderAt()
      await waitFor(() => expect(tiles()).toHaveLength(2))
      const dlg = await openPanel('a')
      fireEvent.click(within(dlg).getByRole('button', { name: 'Fechar terminal Claude Code · NAC-1' }))
      fireEvent.click(within(dlg).getByRole('button', { name: 'Sim, fechar' }))
      // Mesmo diálogo, agora no vizinho da direita.
      await waitFor(() => expect(screen.getByRole('dialog', { name: 'Terminal Claude Code · NAC-2' })).toBe(dlg))
      expect(fn).toHaveBeenCalledWith('/api/terminals/a?remove=1', expect.objectContaining({ method: 'DELETE' }))
      expect(within(within(dlg).getByRole('tablist', { name: 'Terminais' })).getAllByRole('tab')).toHaveLength(1)
      fireEvent.click(within(dlg).getByRole('button', { name: 'Fechar terminal Claude Code · NAC-2' }))
      await waitFor(() => expect(screen.queryByRole('dialog', { name: PANEL })).toBeNull())
      expect(fn).toHaveBeenCalledWith('/api/terminals/b?remove=1', expect.objectContaining({ method: 'DELETE' }))
    })

    it('a aba do ativo que o filtro tirou volta na posição da grade (ordem arrastada)', async () => {
      localStorage.setItem(KEY, JSON.stringify({ order: ['c', 'b', 'a'], sizes: {}, cols: 3, simple: false, tab: 'all', sub: 'all' }))
      let terms: object[] = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) }), info({ id: 'c', card_key: 'NAC-3', started_at: ago(3) })]
      vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url === '/api/terminals' ? terms : []), { status: 200 })))
      const { qc } = renderAt()
      await waitFor(() => expect(tileIds()).toEqual(['c', 'b', 'a']))
      fireEvent.click(within(screen.getByRole('group', { name: 'Estado' })).getByRole('button', { name: 'Ao vivo' }))
      const dlg = await openPanel('b')
      terms = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', ended_at: ago(0), exit_code: 0, started_at: ago(2) }), info({ id: 'c', card_key: 'NAC-3', started_at: ago(3) })]
      await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
      await waitFor(() => expect(tileIds()).toEqual(['c', 'a']))
      const tabs = within(within(dlg).getByRole('tablist', { name: 'Terminais' })).getAllByRole('tab')
      expect(tabs.map((x) => x.textContent)).toEqual(['Claude Code · NAC-3', 'Claude Code · NAC-2 encerrado', 'Claude Code · NAC-1'])
    })

    it('fechar que falha (terminal expirado) recarrega a lista: a aba e o tile somem', async () => {
      let terms: object[] = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', ended_at: ago(0), exit_code: 0, started_at: ago(2) })]
      vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
        if (init?.method === 'DELETE') {
          // Expirou no daemon entre a última lista e o clique.
          terms = terms.filter((t) => (t as { id: string }).id !== 'b')
          return new Response(JSON.stringify({ error: 'terminal não encontrado' }), { status: 404 })
        }
        return new Response(JSON.stringify(url === '/api/terminals' ? terms : []), { status: 200 })
      }))
      renderAt()
      await waitFor(() => expect(tiles()).toHaveLength(2))
      const dlg = await openPanel('a')
      fireEvent.click(within(dlg).getByRole('button', { name: 'Fechar terminal Claude Code · NAC-2' }))
      await waitFor(() => expect(within(dlg).queryByRole('tab', { name: /NAC-2/ })).toBeNull())
      expect(tileIds()).toEqual(['a'])
    })

    it('fechar pelo tile que falha também recarrega a lista', async () => {
      let terms: object[] = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', ended_at: ago(0), exit_code: 0, started_at: ago(2) })]
      vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
        if (init?.method === 'DELETE') {
          terms = terms.filter((t) => (t as { id: string }).id !== 'b')
          return new Response(JSON.stringify({ error: 'terminal não encontrado' }), { status: 404 })
        }
        return new Response(JSON.stringify(url === '/api/terminals' ? terms : []), { status: 200 })
      }))
      renderAt()
      await waitFor(() => expect(tiles()).toHaveLength(2))
      fireEvent.click(within(tile('b')).getByRole('button', { name: 'Fechar terminal' }))
      await waitFor(() => expect(tileIds()).toEqual(['a']))
    })

    it('terminal ativo que encerra com filtro Ao vivo continua na aba', async () => {
      let terms: object[] = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', started_at: ago(2) })]
      vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url === '/api/terminals' ? terms : []), { status: 200 })))
      const { qc } = renderAt()
      await waitFor(() => expect(tiles()).toHaveLength(2))
      fireEvent.click(within(screen.getByRole('group', { name: 'Estado' })).getByRole('button', { name: 'Ao vivo' }))
      const dlg = await openPanel('b')
      terms = [info({ id: 'a', started_at: ago(1) }), info({ id: 'b', card_key: 'NAC-2', ended_at: ago(0), exit_code: 4, started_at: ago(2) })]
      await act(() => qc.invalidateQueries({ queryKey: ['terminals'] }))
      await waitFor(() => expect(tileIds()).toEqual(['a']))
      expect(screen.getByRole('dialog', { name: 'Terminal Claude Code · NAC-2' })).toBe(dlg)
      const tabs = within(within(dlg).getByRole('tablist', { name: 'Terminais' })).getAllByRole('tab')
      expect(tabs.map((x) => x.getAttribute('aria-selected'))).toEqual(['false', 'true'])
      expect(tabs[1]).toHaveAccessibleName('Claude Code · NAC-2 encerrado')
      expect(within(dlg).getByText('encerrado (código 4)')).toBeInTheDocument()
    })

    it('com a paleta aberta sobre o painel, Esc fecha só a paleta', async () => {
      api([info({ id: 'a' })])
      renderAt()
      await screen.findByTestId('tv')
      await openPanel()
      ctrlK()
      const pal = await screen.findByRole('dialog', { name: 'Buscar' })
      fireEvent.keyDown(pal, { key: 'Escape' })
      expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
      expect(screen.getByRole('dialog', { name: PANEL })).toBeInTheDocument()
      fireEvent.keyDown(window, { key: 'Escape' })
      expect(screen.queryByRole('dialog', { name: PANEL })).toBeNull()
    })
  })

  it('mostra carregando', () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})))
    renderAt()
    expect(screen.getByText('Carregando…')).toBeInTheDocument()
  })

  it('mostra erro ao carregar', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500 })))
    renderAt()
    expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível carregar os terminais.')
  })

  it('mostra estado vazio', async () => {
    api([])
    renderAt()
    expect(await screen.findByText('Nenhum terminal aberto. Crie um em Novo terminal.')).toBeInTheDocument()
  })

  describe('Novo terminal', () => {
    const AGENTS = [{ agent: 'claude', detection: { found: true } }]

    it('o botão aparece com zero terminais e abre o diálogo', async () => {
      api([], PROJECTS, [], { '/api/agents': AGENTS })
      renderAt()
      fireEvent.click(await screen.findByRole('button', { name: 'Novo terminal' }))
      expect(screen.getByRole('dialog', { name: 'Novo terminal' })).toBeInTheDocument()
    })

    it('depois de criar, recarrega a lista e abre o painel no terminal novo', async () => {
      let created = false
      api([], PROJECTS, [], {
        '/api/agents': AGENTS,
        '/api/terminals': (init?: RequestInit) => {
          if (init?.method === 'POST') { created = true; return json(info({ id: 'novo', card_key: '', dir: '/w/loja' }), 201) }
          return json(created ? [info({ id: 'novo', card_key: '', dir: '/w/loja' })] : [])
        },
      })
      renderAt()
      fireEvent.click(await screen.findByRole('button', { name: 'Novo terminal' }))
      const dlg = screen.getByRole('dialog', { name: 'Novo terminal' })
      await waitFor(() => expect(within(dlg).getByRole('button', { name: 'Criar terminal' })).toBeEnabled())
      fireEvent.click(within(dlg).getByRole('button', { name: 'Criar terminal' }))
      expect(await screen.findByRole('dialog', { name: PANEL })).toBeInTheDocument()
      expect(screen.queryByRole('dialog', { name: 'Novo terminal' })).toBeNull()
    })

    it('com o diálogo aberto, Ctrl+K não abre a paleta', async () => {
      api([info({ id: 'a' })], PROJECTS, [], { '/api/agents': AGENTS })
      renderAt()
      await screen.findByTestId('tv')
      fireEvent.click(screen.getByRole('button', { name: 'Novo terminal' }))
      await screen.findByRole('dialog', { name: 'Novo terminal' })
      act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })) })
      await settle()
      expect(screen.queryByRole('dialog', { name: 'Buscar' })).toBeNull()
    })

    it('ao fechar o diálogo o foco volta ao botão Novo terminal', async () => {
      api([], PROJECTS, [], { '/api/agents': AGENTS })
      renderAt()
      const btn = await screen.findByRole('button', { name: 'Novo terminal' })
      btn.focus() // o navegador foca o botão clicado
      fireEvent.click(btn)
      expect(screen.getByLabelText('Título')).toHaveFocus()
      fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
      expect(screen.queryByRole('dialog', { name: 'Novo terminal' })).toBeNull()
      expect(btn).toHaveFocus()
    })

    it('o terminal novo leva a grade para a aba Todos e o filtro Todos', async () => {
      let created = false
      const old = info({ id: 'velho', card_key: 'NAC-3', dir: '/w/solo', started_at: ago(5) })
      const novo = info({ id: 'novo', card_key: '', dir: '/w/loja', started_at: ago(0) })
      api([], PROJECTS, [], {
        '/api/agents': AGENTS,
        '/api/terminals': (init?: RequestInit) => {
          if (init?.method === 'POST') { created = true; return json(novo, 201) }
          return json(created ? [novo, old] : [old])
        },
      })
      renderAt()
      await screen.findByTestId('tv')
      fireEvent.click(within(await findTabList()).getByRole('tab', { name: /solo/ }))
      fireEvent.click(screen.getByRole('button', { name: 'Ao vivo' }))
      fireEvent.click(screen.getByRole('button', { name: 'Novo terminal' }))
      const dlg = screen.getByRole('dialog', { name: 'Novo terminal' })
      fireEvent.change(within(dlg).getByLabelText('Projeto'), { target: { value: '1' } })
      await waitFor(() => expect(within(dlg).getByRole('button', { name: 'Criar terminal' })).toBeEnabled())
      fireEvent.click(within(dlg).getByRole('button', { name: 'Criar terminal' }))
      const panel = await screen.findByRole('dialog', { name: PANEL })
      fireEvent.click(within(panel).getByRole('button', { name: 'Fechar' }))
      expect(within(tabList()).getByRole('tab', { name: /Todos/ })).toHaveAttribute('aria-selected', 'true')
      expect(screen.getByRole('button', { name: 'Todos' })).toHaveAttribute('aria-pressed', 'true')
      expect(tileIds()).toContain('novo')
    })
  })

  it('id desconhecido mostra que o terminal não existe mais', async () => {
    api([])
    renderAt('/terminals?id=sumiu')
    expect(await screen.findByText('Este terminal não existe mais (encerrado e removido).')).toBeInTheDocument()
  })

  // Como o servidor: o terminal antigo sai da lista assim que a troca o fecha.
  const sw = (o: object) => ({ session_id: 's1', card_key: 'NAC-1', from: 'a', to: 'b', window: 'five_hour', pct: 91, platform: true, state: 'pending', forced: false, old_terminal_id: '', new_terminal_id: '', error: '', created_at: ago(1), ...o })
  const T1 = info({ id: 't1', card_key: 'NAC-1', dir: '/w/solo', started_at: ago(5) })
  const T2 = info({ id: 't2', card_key: 'NAC-2', dir: '/w/solo', started_at: ago(4) })
  const TN = info({ id: 'tn', card_key: 'NAC-1', dir: '/w/solo', started_at: ago(1) })

  it('troca de conta concluída: o terminal novo ocupa o lugar do antigo na grade', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: ['t2', 't1'], sizes: {}, cols: 2, simple: false, tab: 'all', sub: 'all' }))
    // As trocas chegam depois dos terminais: a vaga do antigo não pode sumir antes.
    api([T2, TN], PROJECTS, [], {
      '/api/account-switches': () => new Promise<Response>((r) => setTimeout(() => r(json([sw({ state: 'done', old_terminal_id: 't1', new_terminal_id: 'tn' })])), 50)),
    })
    renderAt()
    await waitFor(() => expect(tileIds()).toEqual(['t2', 'tn']))
    await waitFor(() => expect(saved().order).toEqual(['t2', 'tn']))
  })

  it('troca de conta em andamento guarda a vaga do antigo até o novo assumir', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: ['t2', 't1'], sizes: {}, cols: 2, simple: false, tab: 'all', sub: 'all' }))
    let terms = [T1, T2]
    let switches = [sw({})]
    api([], PROJECTS, [], {
      '/api/terminals': () => json(terms),
      '/api/account-switches': () => json(switches),
    })
    const { qc } = renderAt()
    await waitFor(() => expect(tileIds()).toEqual(['t2', 't1']))
    const reload = async (kind: string) => { await act(async () => { invalidateForKind(qc, kind) }); await settle() }

    // A troca começa: o antigo já saiu da lista do servidor, a vaga fica.
    switches = [sw({ state: 'running', old_terminal_id: 't1' })]
    await reload('switches')
    terms = [T2]
    await reload('terminals')
    expect(tileIds()).toEqual(['t2'])
    expect(saved().order).toEqual(['t2', 't1'])

    // O novo aparece antes de a troca terminar.
    terms = [T2, TN]
    await reload('terminals')
    expect(saved().order).toContain('t1')

    // Troca concluída: o novo ocupa a vaga do antigo.
    switches = [sw({ state: 'done', old_terminal_id: 't1', new_terminal_id: 'tn' })]
    await reload('switches')
    await waitFor(() => expect(tileIds()).toEqual(['t2', 'tn']))
    expect(saved().order).toEqual(['t2', 'tn'])
  })

  it('a grade troca o tile já com a troca em running e o novo terminal na lista', async () => {
    localStorage.setItem(KEY, JSON.stringify({ order: ['t2', 't1'], sizes: {}, cols: 2, simple: false, tab: 'all', sub: 'all' }))
    api([T2, TN], PROJECTS, [], {
      '/api/account-switches': () => json([sw({ state: 'running', old_terminal_id: 't1', new_terminal_id: 'tn' })]),
    })
    renderAt()
    await waitFor(() => expect(tileIds()).toEqual(['t2', 'tn']))
    await waitFor(() => expect(saved().order).toEqual(['t2', 'tn']))
  })
})
