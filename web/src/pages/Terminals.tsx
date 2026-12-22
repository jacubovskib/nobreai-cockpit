import { memo, useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { isLive, useTerminals, type TerminalInfo } from '../api/terminals'
import { useAccountSwitches, useCards, useCompanies, useContextLive, useOverview, useProjects, useSettings } from '../api/queries'
import type { ActiveSession, CardSummary, Company, LiveContextSummary, Project } from '../api/types'
import { useProjectFilter } from '../app/project'
import { companyOfProject, spaceColor } from '../app/spaceColor'
import { agentInfo } from '../ui/agents'
import { GridTile } from './terminals/GridTile'
import { NewTerminal } from './terminals/NewTerminal'
import { Palette } from './terminals/Palette'
import { PlanStrip } from './terminals/PlanStrip'
import { TerminalFocusLayout, type FocusItem } from './terminals/TerminalFocusLayout'
import { TerminalPanel, type PanelTab } from './terminals/TerminalPanel'
import { ctxLimit, tileMeter } from './terminals/contextLevel'
import {
  FULL_H, chips, move, place, reconcile, replaceId, sizeOf, step, tabs, toggleFull, visible,
  type Cols, type Layout, type Placed, type StateFilter, type TileSize,
} from './terminals/gridModel'
import { loadLayout, saveLayout } from './terminals/gridStore'
import { loadSeen, saveSeen } from './terminals/seenStore'
import { dropDraft } from './terminals/inputDrafts'
import { liveSet } from './terminals/liveBudget'
import { nextActive, panelStrip, tabLabel } from './terminals/panelModel'
import { matchSessions } from './terminals/sessionMatch'
import { ACTIVITY_META, computeTerminalActivity, type TerminalActivity } from './terminals/terminalActivity'
import { useOnScreen } from './terminals/useOnScreen'
import { usePageHidden } from './terminals/usePageHidden'

// Listas vazias fixas: um [] novo a cada render quebraria o memo dos tiles.
const NO_PROJECTS: Project[] = []
const NO_COMPANIES: Company[] = []
const NO_CARDS: CardSummary[] = []
const NO_SESSIONS: ActiveSession[] = []
const NO_CTX: LiveContextSummary[] = []

type Action =
  | { type: 'reconcile'; newestFirst: string[]; keep: string[] }
  | { type: 'reset'; newestFirst: string[] }
  | { type: 'replace'; from: string; to: string }
  | { type: 'cols'; cols: Cols }
  | { type: 'simple'; simple: boolean }
  | { type: 'tab'; tab: Layout['tab']; sub?: Layout['sub'] }
  | { type: 'sub'; sub: Layout['sub'] }
  | { type: 'step'; id: string; dir: 1 | -1 }
  | { type: 'full'; id: string }
  | { type: 'expand'; id: string }
  | { type: 'resize'; id: string; size: TileSize }
  | { type: 'move'; id: string; target: string; after: boolean }

const withSize = (l: Layout, id: string, s: TileSize): Layout => ({ ...l, sizes: { ...l.sizes, [id]: s } })
const sameList = (a: string[], b: string[]) => a.length === b.length && a.every((x, i) => x === b[i])

function reducer(l: Layout, a: Action): Layout {
  switch (a.type) {
    case 'reconcile': {
      // Sem mudança devolve o mesmo objeto: a lista recarregada não regrava o layout.
      // keep: ids fora da lista que guardam a vaga (troca de conta em andamento).
      const n = reconcile(l, [...a.newestFirst, ...a.keep], a.newestFirst)
      return sameList(n.order, l.order) && Object.keys(n.sizes).length === Object.keys(l.sizes).length ? l : n
    }
    case 'replace': return replaceId(l, a.from, a.to)
    case 'reset': return { ...l, order: a.newestFirst, sizes: {} }
    case 'cols': return { ...l, cols: a.cols }
    case 'simple': return { ...l, simple: a.simple }
    case 'tab': return { ...l, tab: a.tab, sub: a.sub ?? 'all' }
    case 'sub': return { ...l, sub: a.sub }
    case 'step': return withSize(l, a.id, step(sizeOf(l, a.id), a.dir, l.cols))
    case 'full': return withSize(l, a.id, toggleFull(sizeOf(l, a.id), l.cols))
    case 'expand': {
      // Linha toda; se já estiver, fica como está (toggleFull desfaria).
      const s = sizeOf(l, a.id)
      return s.span >= l.cols && s.h === FULL_H ? l : withSize(l, a.id, { span: l.cols, h: FULL_H })
    }
    case 'resize': return withSize(l, a.id, a.size)
    case 'move': {
      const order = move(l.order, a.id, a.target, a.after)
      return order === l.order ? l : { ...l, order }
    }
  }
}

// Quebras da grade: 2 colunas abaixo de 1100 px, 1 abaixo de 700 px. Só limita
// o que aparece; a preferência salva não muda.
const NARROW = '(max-width: 1099.98px)'
const PHONE = '(max-width: 699.98px)'
function readMaxCols(): Cols {
  if (typeof window.matchMedia !== 'function') return 3
  if (window.matchMedia(PHONE).matches) return 1
  return window.matchMedia(NARROW).matches ? 2 : 3
}
function useMaxCols(): Cols {
  const [max, setMax] = useState<Cols>(readMaxCols)
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return
    const lists = [window.matchMedia(NARROW), window.matchMedia(PHONE)]
    const on = () => setMax(readMaxCols())
    lists.forEach((m) => m.addEventListener?.('change', on))
    return () => lists.forEach((m) => m.removeEventListener?.('change', on))
  }, [])
  return max
}

// Ações dos tiles, todas por id. O objeto é criado uma vez só.
interface TileActions {
  focus(id: string): void
  open(id: string): void // abre o painel grande do terminal
  wake(id: string): void
  step(id: string, dir: 1 | -1): void
  full(id: string): void
  resize(id: string, s: TileSize): void
  dragStart(id: string): void
  dragOver(id: string, after: boolean): void
  drop(id: string, after: boolean): void
  dragEnd(): void
  restarted(terminalId: string): void // "Limpar e continuar" abriu o agente novo neste terminal
  closed(id: string): void // × fechou o terminal: atualiza a lista
  closeFailed(id: string): void // × falhou (talvez já expirado): atualiza a lista
}

interface SlotProps {
  t: TerminalInfo; project: Project | null; projects: Project[]
  company?: Company | null
  activity?: TerminalActivity
  span: number; h: number; cols: Cols; simple: boolean
  live: boolean; focused: boolean; dropMark: 'before' | 'after' | null
  actions: TileActions
  // Sessão casada e contexto dela, só primitivos (vêm do tileMeter).
  cardKey: string; sessionId: string
  ctxPct: number | null; ctxTokens: number; ctxWindow: number; ctxPctOnly: boolean; ctxLimit: number
  whereStopped: string; whereStoppedAt: string | null
}

// TileSlot recebe só valores simples e objetos estáveis, e monta o tamanho e
// os callbacks do GridTile por id: mexer num tile não redesenha os outros.
const TileSlot = memo(function TileSlot({ t, span, h, actions, ...rest }: SlotProps) {
  const id = t.id
  const size = useMemo(() => ({ span, h }), [span, h])
  const onFocus = useCallback(() => actions.focus(id), [actions, id])
  const onWake = useCallback(() => actions.wake(id), [actions, id])
  const onStep = useCallback((dir: 1 | -1) => actions.step(id, dir), [actions, id])
  const onToggleFull = useCallback(() => actions.full(id), [actions, id])
  const onResize = useCallback((s: TileSize) => actions.resize(id, s), [actions, id])
  const onDragStart = useCallback(() => actions.dragStart(id), [actions, id])
  const onDragOverTile = useCallback((after: boolean) => actions.dragOver(id, after), [actions, id])
  const onDropTile = useCallback((after: boolean) => actions.drop(id, after), [actions, id])
  const onOpen = useCallback(() => actions.open(id), [actions, id])
  const onRestarted = useCallback((tid: string) => actions.restarted(tid), [actions])
  const onClosed = useCallback(() => actions.closed(id), [actions, id])
  const onCloseFailed = useCallback(() => actions.closeFailed(id), [actions, id])
  return (
    <GridTile
      {...rest} t={t} size={size}
      onFocus={onFocus} onWake={onWake} onStep={onStep} onToggleFull={onToggleFull} onResize={onResize}
      onDragStart={onDragStart} onDragOverTile={onDragOverTile} onDropTile={onDropTile} onDragEnd={actions.dragEnd}
      onOpen={onOpen} onRestarted={onRestarted} onClosed={onClosed} onCloseFailed={onCloseFailed}
    />
  )
})

const seg = (on: boolean): React.CSSProperties => ({
  minHeight: 36, padding: '0 12px', borderRadius: 999, font: 'inherit', fontSize: 13, cursor: 'pointer',
  background: on ? '#2A2F3A' : 'transparent', color: on ? '#fff' : '#C3C8D2', border: `1px solid ${on ? '#4A505D' : '#2E333E'}`,
})
const groupStyle: React.CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 6 }
const count: React.CSSProperties = { color: 'var(--text-2)' }
const COLS: Cols[] = [1, 2, 3]

export function Terminals() {
  const pageHidden = usePageHidden()
  const pollTerminals = import.meta.env.MODE !== 'test' && !pageHidden ? 3000 : false
  const { data, isPending, isError } = useTerminals(pollTerminals)
  const projectsQ = useProjects()
  const projects = projectsQ.data ?? NO_PROJECTS
  const companiesQ = useCompanies()
  const companies = Array.isArray(companiesQ.data) ? companiesQ.data : NO_COMPANIES
  const cardsQ = useCards()
  const cards = Array.isArray(cardsQ.data) ? cardsQ.data : NO_CARDS
  // Respostas fora do formato (ou com erro) deixam a grade sem medidor, sem lançar.
  const overviewQ = useOverview()
  const sessions = Array.isArray(overviewQ.data?.active) ? overviewQ.data.active : NO_SESSIONS
  const ctxQ = useContextLive()
  const ctxRows = Array.isArray(ctxQ.data) ? ctxQ.data : NO_CTX
  const settingsQ = useSettings()
  const limit = ctxLimit(settingsQ.data?.context_warn_pcts)
  const { root, app, companyId, visibleProjects } = useProjectFilter()
  const [params] = useSearchParams()
  const selected = params.get('id') ?? ''
  const hasFilter = params.has('projeto')

  const [layout, dispatch] = useReducer(reducer, undefined, loadLayout)
  const [filter, setFilter] = useState<StateFilter>('all')
  const [focused, setFocused] = useState<string | null>(null)
  // Paleta Ctrl+K: estado só da página; nada que vá para o TileSlot depende dele.
  const [palette, setPalette] = useState(false)
  const [mark, setMark] = useState<{ id: string; after: boolean } | null>(null)
  // lastUsed e woken ficam em ref: lidos no render, mudam junto com o foco.
  const lastUsed = useRef<Record<string, number>>({})
  const woken = useRef(new Set<string>())
  const wasAlive = useRef(new Set<string>())
  const wasLive = useRef(new Set<string>())
  const dragging = useRef<string | null>(null)
  // Estado (não ref): a rolagem roda no render que já aplicou o "linha toda".
  const [scrollTo, setScrollTo] = useState<string | null>(null)
  // Terminal do agente novo de um "Limpar e continuar": ganha o foco quando chega na lista.
  const [pendingFocus, setPendingFocus] = useState<string | null>(null)
  // Terminal aberto no painel grande; pendingOpen espera o id chegar na lista.
  const [open, setOpen] = useState<string | null>(null)
  const [pendingOpen, setPendingOpen] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [creatingForSplit, setCreatingForSplit] = useState(false)
  const [createPreset, setCreatePreset] = useState<'cheapest' | undefined>(undefined)
  const [focusView, setFocusView] = useState(false)
  // seenAt registra quando o usuário focou/abriu cada terminal (para limpar o estado "Terminou").
  const [seenAt, setSeenAt] = useState<Record<string, number>>(loadSeen)
  const seenInit = useRef(false)
  const qc = useQueryClient()
  const gridRef = useRef<HTMLDivElement>(null)
  const onScreen = useOnScreen(gridRef)
  const maxCols = useMaxCols()
  const cols = Math.min(layout.cols, maxCols) as Cols

  const markSeen = useCallback((id: string) => {
    const now = Date.now()
    setSeenAt((prev) => ({ ...prev, [id]: now }))
  }, [])

  const actions = useMemo<TileActions>(() => ({
    focus(id) { lastUsed.current[id] = Date.now(); markSeen(id); setFocused(id) },
    open(id) { lastUsed.current[id] = Date.now(); markSeen(id); setFocused(id); setOpen(id) },
    wake(id) { woken.current.add(id); lastUsed.current[id] = Date.now(); markSeen(id); setFocused(id) },
    step(id, dir) { dispatch({ type: 'step', id, dir }) },
    full(id) { dispatch({ type: 'full', id }) },
    resize(id, size) { dispatch({ type: 'resize', id, size }) },
    dragStart(id) { dragging.current = id },
    dragOver(id, after) {
      if (dragging.current === null) return
      // Sobre o próprio tile não há onde soltar: tira o marcador.
      if (dragging.current === id) { setMark(null); return }
      setMark((m) => (m && m.id === id && m.after === after ? m : { id, after }))
    },
    drop(id, after) {
      const from = dragging.current
      dragging.current = null
      setMark(null)
      if (from !== null && from !== id) dispatch({ type: 'move', id: from, target: id, after })
    },
    dragEnd() { dragging.current = null; setMark(null) },
    restarted(terminalId) { setPendingFocus(terminalId) },
    closed() { qc.invalidateQueries({ queryKey: ['terminals'] }) },
    closeFailed() { qc.invalidateQueries({ queryKey: ['terminals'] }) },
  }), [])

  // Troca de conta: o servidor encerra o terminal antigo, mas o mantém na lista
  // (encerrado) até o novo existir, e só então o tira. Enquanto a troca roda
  // (ou terminou e o novo ainda não chegou na lista lida aqui), o id antigo
  // guarda a vaga na grade (held); com a troca concluída e o novo na lista, o
  // novo entra no lugar do antigo (swapped).
  const switchesQ = useAccountSwitches()
  const { swapped, held } = useMemo(() => {
    const ids = new Set((data ?? []).map((t) => t.id))
    const swapped: { from: string; to: string }[] = []
    const held: string[] = []
    if (!Array.isArray(switchesQ.data)) return { swapped, held }
    for (const s of switchesQ.data) {
      if (!s.old_terminal_id) continue
      if ((s.state === 'done' || s.state === 'running') && s.new_terminal_id && ids.has(s.new_terminal_id)) swapped.push({ from: s.old_terminal_id, to: s.new_terminal_id })
      else if (s.state === 'running' || (s.state === 'done' && s.new_terminal_id)) held.push(s.old_terminal_id)
    }
    return { swapped, held }
  }, [data, switchesQ.data])
  // Resposta atrasada que ainda traga o antigo não o devolve à grade como novo.
  const oldIds = useMemo(() => new Set(swapped.map((w) => w.from)), [swapped])
  // Mais novo primeiro, como a tabela de antes; terminal novo entra no início.
  const list = useMemo(() => [...(data ?? [])].filter((t) => !oldIds.has(t.id)).sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at)), [data, oldIds])
  const hasKiro = useMemo(() => list.some((t) => t.agent === 'kiro'), [list])
  // Sessão casada por terminal (pelo pid) e o que o tile mostra dela. Os
  // objetos são novos a cada leitura; o tile recebe só os primitivos.
  const ctxById = useMemo(() => new Map(ctxRows.map((c) => [c.id, c])), [ctxRows])
  const matched = useMemo(() => matchSessions(list, sessions), [list, sessions])
  const meters = useMemo(
    () => new Map(list.map((t) => [t.id, tileMeter(t, matched.get(t.id), ctxById.get(matched.get(t.id)?.id ?? ''))])),
    [list, matched, ctxById],
  )
  const allPlaced = useMemo(() => place(list, projects, cards, meters), [list, projects, cards, meters])
  const visibleIdSet = useMemo(() => new Set(visibleProjects.map((p) => p.id)), [visibleProjects])
  const placed = useMemo(
    () => (companyId === null ? allPlaced : allPlaced.filter((x) => { const pid = x.subId ?? x.rootId; return pid !== null && visibleIdSet.has(pid) })),
    [allPlaced, companyId, visibleIdSet],
  )
  const placedById = useMemo(() => new Map<string, Placed>(placed.map((x) => [x.t.id, x])), [placed])
  const projectById = useMemo(() => new Map(projects.map((p) => [p.id, p])), [projects])
  const tabList = useMemo(() => tabs(placed, projects), [placed, projects])

  // Aba ou chip salvos sem terminal caem em "Todos" (sem regravar). Antes da
  // lista, dos projetos, dos cards e da overview chegarem, vale o salvo (o card
  // e a sessão casada decidem o projeto do terminal). Overview com erro não
  // está pendente: a grade segue sem ela.
  const ready = !!data && !projectsQ.isPending && !cardsQ.isPending && !overviewQ.isPending
  const tab = !ready || tabList.some((x) => x.id === layout.tab) ? layout.tab : 'all'
  const chipList = useMemo(() => chips(placed, projects, tab), [placed, projects, tab])
  const sub = !ready || layout.sub === 'all' || chipList.some((x) => x.id === layout.sub) ? layout.sub : 'all'
  const shown = visible(placed, { ...layout, tab, sub }, filter)
  // Mesma ordem da grade sem o filtro de estado: referência da faixa de abas.
  const gridAll = visible(placed, { ...layout, tab, sub }, 'all')

  // Terminal que encerra com o tile ligado continua ligado (entra em woken),
  // para quem assiste não perder a saída final. Tem de ser no render: um
  // efeito chegaria depois do render que já pausou o tile. Adicionar a um Set
  // é idempotente, então render repetido não muda nada.
  const ended = new Set(list.filter((t) => !isLive(t)).map((t) => t.id))
  for (const id of ended) if (wasAlive.current.has(id) && wasLive.current.has(id)) woken.current.add(id)

  const live = liveSet({
    ids: shown.map((t) => t.id),
    onScreen,
    ended,
    woken: woken.current,
    focused,
    lastUsed: lastUsed.current,
    // Com o painel aberto nenhum tile fica ligado (mesmo caminho da aba escondida).
    pageHidden: pageHidden || open !== null,
  })

  // Vivos e ligados do último render aplicado: a recarga seguinte compara com eles.
  useEffect(() => {
    wasAlive.current = new Set(list.filter(isLive).map((t) => t.id))
    wasLive.current = live
  })

  useEffect(() => {
    for (const w of swapped) {
      dispatch({ type: 'replace', from: w.from, to: w.to })
      setOpen((cur) => (cur === w.from ? w.to : cur))
      setFocused((cur) => (cur === w.from ? w.to : cur))
    }
  }, [swapped])
  // Espera as trocas chegarem: sem elas, a vaga do terminal antigo sairia da
  // ordem antes de o novo ocupá-la.
  const switchesPending = switchesQ.isPending
  useEffect(() => {
    if (data && !switchesPending) dispatch({ type: 'reconcile', newestFirst: list.map((t) => t.id), keep: held })
  }, [data, list, held, switchesPending])
  useEffect(() => { saveLayout(layout) }, [layout])
  // O "já vi" persiste: sem isso, recarregar a página trazia "Terminou" de volta em todo terminal parado.
  useEffect(() => { if (data) saveSeen(seenAt, data.map((t) => t.id)) }, [seenAt, data])

  // Abertura, uma vez: ?id= vence e abre "Todos"; sem id, o filtro global
  // escolhe a aba (depois que os projetos chegam); sem os dois, a última usada.
  const opened = useRef(false)
  const rawFilter = `${params.get('projeto') ?? ''}:${params.get('app') ?? ''}`
  const prevRawFilter = useRef(rawFilter)
  useEffect(() => {
    if (opened.current) return
    if (selected) { opened.current = true; dispatch({ type: 'tab', tab: 'all' }); return }
    if (!hasFilter) { opened.current = true; return }
    if (projectsQ.isPending) return
    opened.current = true
    if (root) dispatch({ type: 'tab', tab: root.id, sub: app === null ? 'all' : app })
  }, [selected, hasFilter, projectsQ.isPending, root, app])
  // Trocar o projeto ou o app na barra lateral enquanto a tela já está aberta
  // acompanha na aba (e na faixa de plano) sem depender de recarregar a página.
  useEffect(() => {
    if (!opened.current) return
    if (prevRawFilter.current === rawFilter) return
    if (hasFilter && projectsQ.isPending) return
    prevRawFilter.current = rawFilter
    if (root) dispatch({ type: 'tab', tab: root.id, sub: app === null ? 'all' : app })
    else dispatch({ type: 'tab', tab: 'all' })
  }, [rawFilter, hasFilter, projectsQ.isPending, root, app])

  // ?id=X, uma vez por id: em foco, linha toda, rolado até ele. Só conta como
  // atendido quando X está na lista: um terminal recém-criado pode chegar
  // numa recarga depois de uma lista velha do cache.
  const handledId = useRef('')
  useEffect(() => {
    if (!selected || !data || handledId.current === selected) return
    if (!data.some((t) => t.id === selected)) return
    handledId.current = selected
    dispatch({ type: 'expand', id: selected })
    actions.focus(selected)
    setScrollTo(selected)
  }, [selected, data, actions])
  // O agente novo entra no início da grade pelo reconcile; quando chega, fica
  // em foco e rolado até ele (sem trocar de aba nem ampliar o tile).
  useEffect(() => {
    if (!pendingFocus || !data?.some((t) => t.id === pendingFocus)) return
    actions.focus(pendingFocus)
    setScrollTo(pendingFocus)
    setPendingFocus(null)
  }, [pendingFocus, data, actions])
  // Abre o painel quando o terminal pedido chega na lista. A grade vai para
  // "Todos" (aba e estado), como no ?id=: ao fechar o painel o tile está lá.
  useEffect(() => {
    if (!pendingOpen || !data?.some((t) => t.id === pendingOpen)) return
    dispatch({ type: 'tab', tab: 'all' })
    setFilter('all')
    actions.open(pendingOpen)
    setPendingOpen(null)
  }, [pendingOpen, data, actions])
  // Terminal ativo que sai de `data` (sair só de `shown` não conta) passa a
  // vez ao vizinho da faixa de antes da recarga; sem vizinho, o painel fecha.
  // Se o terminal aberto foi substituído numa troca de conta/agente (swapped),
  // acompanha imediatamente o novo id sem desmontar o painel.
  const prevStrip = useRef<string[]>([])
  const openSwapped = open === null ? null : (swapped.find((w) => w.from === open)?.to ?? open)
  const active = openSwapped === null || !data || data.some((t) => t.id === openSwapped)
    ? openSwapped
    : nextActive(prevStrip.current, openSwapped, new Set(data.map((t) => t.id)))
  useEffect(() => {
    if (active === open) return
    if (active === null) setOpen(null)
    else actions.open(active)
  }, [active, open, actions])
  // Sem dependências: rola assim que o tile aparecer na grade.
  useEffect(() => {
    if (!scrollTo) return
    const el = Array.from(gridRef.current?.querySelectorAll('[data-tile]') ?? []).find((x) => x.getAttribute('data-tile') === scrollTo)
    if (!el) return
    setScrollTo(null)
    el.scrollIntoView?.({ block: 'nearest' })
  })

  // Ctrl+K: um listener só. Com o foco no terminal em "Interagir" a tecla é do
  // agente e passa direto; com o diálogo "Novo terminal" aberto não há paleta.
  const creatingRef = useRef(creating)
  creatingRef.current = creating
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k')) return
      if (creatingRef.current) return
      if (document.activeElement?.closest('[data-interactive="1"]')) return
      e.preventDefault()
      setPalette(true)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  const closePalette = useCallback(() => setPalette(false), [])
  const target = focused === null ? undefined : list.find((t) => t.id === focused)
  const targetPlaced = target ? placedById.get(target.id) : undefined
  const targetPid = targetPlaced ? targetPlaced.subId ?? targetPlaced.rootId : null
  const targetCard = target ? meters.get(target.id)?.cardKey ?? '' : ''

  const openT = active === null ? undefined : list.find((t) => t.id === active)

  // Inicializa terminais já encerrados como vistos na primeira carga para não piscar "Terminou" antigo.
  useEffect(() => {
    if (seenInit.current || !data) return
    seenInit.current = true
    const init: Record<string, number> = {}
    const now = Date.now()
    for (const t of data) {
      if (!isLive(t)) init[t.id] = now
    }
    if (Object.keys(init).length > 0) setSeenAt((prev) => ({ ...init, ...prev }))
  }, [data])

  const cardByKey = useMemo(() => new Map(cards.map((c) => [c.key, c])), [cards])
  const activityById = useMemo(() => {
    const map = new Map<string, TerminalActivity>()
    const now = Date.now()
    for (const t of list) {
      const m = meters.get(t.id)
      const card = m?.cardKey ? cardByKey.get(m.cardKey) : undefined
      const isFocusedNow = (open !== null && open === t.id) || (focusView && focused === t.id)
      const effectiveSeen = isFocusedNow ? Math.max(seenAt[t.id] ?? 0, now) : (seenAt[t.id] ?? 0)
      const hasOpenQuestion = card?.signal === 'aguardando_voce' || (card?.readiness?.items?.some((c) => c.rule === 'no_open_questions' && !c.ok) ?? false)
      const res = computeTerminalActivity({
        terminal: t,
        session: matched.get(t.id),
        openQuestions: hasOpenQuestion ? 1 : 0,
        seenAt: effectiveSeen,
        nowMs: now,
      })
      map.set(t.id, res.state)
    }
    return map
  }, [list, meters, cardByKey, matched, seenAt, open, focusView, focused])

  const activityCounts = useMemo(() => {
    const counts: Record<TerminalActivity, string[]> = { waiting: [], working: [], done: [], idle: [], ended: [] }
    for (const t of list) {
      const st = activityById.get(t.id) ?? 'idle'
      counts[st].push(t.id)
    }
    return counts
  }, [list, activityById])

  const jumpToActivity = useCallback((st: TerminalActivity) => {
    const ids = activityCounts[st]
    if (ids.length === 0) return
    const curIdx = focused ? ids.indexOf(focused) : -1
    const nextId = ids[(curIdx + 1) % ids.length]
    dispatch({ type: 'tab', tab: 'all' })
    setFilter('all')
    if (open !== null) actions.open(nextId)
    else {
      actions.focus(nextId)
      setScrollTo(nextId)
    }
  }, [activityCounts, focused, open, actions])

  const panelTabs = openT ? panelStrip(shown, gridAll, openT).map((t): PanelTab => {
    const x = placedById.get(t.id)
    const pid = x ? x.subId ?? x.rootId : null
    const project = pid === null ? null : projectById.get(pid) ?? null
    const company = companyOfProject(project, companies)
    const m = meters.get(t.id)
    const cardKey = m?.cardKey ?? ''
    return {
      t,
      label: tabLabel(t, cardKey, project?.name ?? ''),
      project,
      company,
      activity: activityById.get(t.id),
      cardKey,
      sessionId: m?.sessionId,
      ctxPct: m?.ctxPct ?? null,
    }
  }) : []
  // Ordem da faixa deste render: a próxima recarga escolhe o vizinho por ela.
  // Só com `open` já em dia: até o vizinho assumir, vale a faixa de antes.
  useEffect(() => { if (active === open) prevStrip.current = panelTabs.map((x) => x.t.id) })
  const closePanel = useCallback(() => setOpen(null), [])
  const panelClosed = useCallback((id: string) => {
    dropDraft(id)
    qc.invalidateQueries({ queryKey: ['terminals'] })
  }, [qc])

  const current = list.find((t) => t.id === selected)
  // Projeto ativo para os limites do plano: chip > aba > filtro global (quando
  // a aba dele caiu em "Todos" por ainda não ter terminal).
  const planProjectId =
    typeof sub === 'number' ? sub
    : typeof tab === 'number' ? tab
    : hasFilter && root && layout.tab === root.id ? (typeof app === 'number' ? app : root.id)
    : null
  const planExact =
    typeof sub === 'number' || sub === 'geral'
    || (tab === 'all' && hasFilter && root != null && layout.tab === root.id && (app === 'geral' || typeof app === 'number'))

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, height: '100%' }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12 }}>
        <h1 style={{ fontSize: 26, fontWeight: 600, letterSpacing: '-0.02em', marginRight: 'auto' }}>Terminais</h1>
        <button type="button" style={seg(false)} onClick={() => { setCreatePreset(undefined); setCreating(true) }}>Novo terminal</button>
        {list.length > 0 && (
          <>
            <button
              type="button"
              aria-pressed={focusView}
              style={{
                ...seg(focusView),
                borderColor: focusView ? '#4E6AA8' : '#2E333E',
                background: focusView ? '#222836' : 'transparent',
              }}
              onClick={() => setFocusView((v) => !v)}
            >
              {focusView ? 'Voltar à grade' : 'Modo Foco / Chat'}
            </button>
            {!focusView && (
              <>
                <div role="group" aria-label="Modo" style={groupStyle}>
                  <button type="button" aria-pressed={layout.simple} style={seg(layout.simple)} onClick={() => dispatch({ type: 'simple', simple: true })}>Simples</button>
                  <button type="button" aria-pressed={!layout.simple} style={seg(!layout.simple)} onClick={() => dispatch({ type: 'simple', simple: false })}>Detalhado</button>
                </div>
                <div role="group" aria-label="Colunas" style={groupStyle}>
                  {COLS.map((n) => (
                    <button key={n} type="button" aria-label={n === 1 ? '1 coluna' : `${n} colunas`} aria-pressed={layout.cols === n} style={seg(layout.cols === n)} onClick={() => dispatch({ type: 'cols', cols: n })}>{n}</button>
                  ))}
                </div>
              </>
            )}
            <div role="group" aria-label="Estado" style={groupStyle}>
              <button type="button" aria-pressed={filter === 'all'} style={seg(filter === 'all')} onClick={() => setFilter('all')}>Todos</button>
              <button type="button" aria-pressed={filter === 'live'} style={seg(filter === 'live')} onClick={() => setFilter('live')}>Ao vivo</button>
            </div>
            {!focusView && (
              <button type="button" style={seg(false)} onClick={() => dispatch({ type: 'reset', newestFirst: list.map((t) => t.id) })}>Restaurar layout</button>
            )}
            <button type="button" style={seg(false)} onClick={() => setPalette(true)}>Buscar <kbd>Ctrl K</kbd></button>
          </>
        )}
      </div>
      {list.length > 0 && <PlanStrip simple={layout.simple} hasKiro={hasKiro} projectId={planProjectId} exact={planExact} companyId={companyId} />}
      {isError && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>Não foi possível carregar os terminais.</p>}
      {isPending && <p className="placeholder">Carregando…</p>}
      {!isPending && !isError && list.length === 0 && (
        <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum terminal aberto. Crie um em Novo terminal.</p>
      )}
      {!isPending && !isError && selected && !current && (
        <p role="status" style={{ margin: 0, color: 'var(--text-2)' }}>Este terminal não existe mais (encerrado e removido).</p>
      )}
      {list.length > 0 && (
        <div role="status" aria-label="Resumo de atividade dos terminais" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
          {(['waiting', 'working', 'done', 'idle'] as const).map((st) => {
            const n = activityCounts[st].length
            const m = ACTIVITY_META[st]
            return (
              <button
                key={st}
                type="button"
                disabled={n === 0}
                onClick={() => jumpToActivity(st)}
                className={st === 'waiting' && n > 0 ? 'term-attention-waiting' : undefined}
                title={n > 0 ? `Ir para terminal: ${m.label}` : `Nenhum terminal em ${m.label}`}
                style={{
                  display: 'inline-flex', alignItems: 'center', gap: 6, minHeight: 28, padding: '0 10px',
                  borderRadius: 999, font: 'inherit', fontSize: 12, fontWeight: n > 0 && (st === 'waiting' || st === 'done') ? 600 : 500,
                  cursor: n > 0 ? 'pointer' : 'default',
                  color: n > 0 ? m.color : 'var(--text-2)',
                  background: n > 0 ? m.bg : 'transparent',
                  border: `1px solid ${n > 0 ? m.border : 'var(--border)'}`,
                  opacity: n > 0 ? 1 : 0.6,
                }}
              >
                <span
                  aria-hidden="true"
                  className={st === 'waiting' && n > 0 ? 'term-dot-waiting' : undefined}
                  style={{ width: 6, height: 6, borderRadius: '50%', background: n > 0 ? m.color : 'var(--text-2)' }}
                />
                <span>{m.label}</span>
                <strong>{n}</strong>
              </button>
            )
          })}
        </div>
      )}
      {list.length > 0 && (
        <div role="tablist" aria-label="Projetos" style={groupStyle}>
          {tabList.map((x) => {
            const proj = typeof x.id === 'number' ? projectById.get(x.id) ?? null : null
            const compColor = spaceColor(companyOfProject(proj, companies))
            return (
              <button
                key={x.id}
                type="button"
                role="tab"
                aria-selected={tab === x.id}
                style={{
                  ...seg(tab === x.id),
                  display: 'inline-flex', alignItems: 'center', gap: 6,
                  boxShadow: compColor ? `inset 0 2px 0 ${compColor}` : undefined,
                }}
                onClick={() => dispatch({ type: 'tab', tab: x.id })}
              >
                {compColor && <span aria-hidden="true" style={{ width: 7, height: 7, borderRadius: '50%', background: compColor }} />}
                {x.name} <span style={count}>{x.count}</span>
              </button>
            )
          })}
        </div>
      )}
      {chipList.length > 0 && (
        <div role="group" aria-label="Subprojetos" style={groupStyle}>
          {chipList.map((x) => (
            <button key={x.id} type="button" aria-pressed={sub === x.id} style={seg(sub === x.id)} onClick={() => dispatch({ type: 'sub', sub: x.id })}>
              {x.name} <span style={count}>{x.count}</span>
            </button>
          ))}
        </div>
      )}
      {list.length > 0 && ready && shown.length === 0 && (
        <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum terminal ao vivo nesta aba.</p>
      )}
      {focusView && shown.length > 0 && (
        <TerminalFocusLayout
          items={shown.map<FocusItem>((t) => {
            const x = placedById.get(t.id)
            const pid = x ? x.subId ?? x.rootId : null
            const project = pid === null ? null : projectById.get(pid) ?? null
            const m = meters.get(t.id)!
            return {
              t,
              project,
              company: companyOfProject(project, companies),
              activity: activityById.get(t.id),
              cardKey: m.cardKey,
              sessionId: m.sessionId,
              ctxPct: m.ctxPct,
              whereStopped: m.whereStopped,
            }
          })}
          activeId={focused}
          projects={projects}
          ctxLimit={limit}
          onSelect={actions.focus}
          onCreateNew={() => { setCreatePreset(undefined); setCreating(true) }}
          onCreateCheapest={() => { setCreatePreset('cheapest'); setCreating(true) }}
          onOpenPanel={actions.open}
        />
      )}
      {/* A grade existe sempre: é a raiz que o useOnScreen observa. */}
      <div
        ref={gridRef}
        data-testid="grade"
        style={{
          display: focusView ? 'none' : 'grid',
          gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
          gap: 12,
          alignItems: 'start',
        }}
      >
        {!focusView && shown.map((t) => {
          const x = placedById.get(t.id)
          const pid = x ? x.subId ?? x.rootId : null
          const project = pid === null ? null : projectById.get(pid) ?? null
          const s = sizeOf(layout, t.id)
          const m = meters.get(t.id)!
          return (
            <TileSlot
              key={t.id}
              t={t}
              project={project}
              projects={projects}
              company={companyOfProject(project, companies)}
              activity={activityById.get(t.id)}
              span={Math.min(s.span, cols)}
              h={s.h}
              cols={cols}
              simple={layout.simple}
              live={live.has(t.id)}
              focused={focused === t.id}
              dropMark={mark?.id === t.id ? (mark.after ? 'after' : 'before') : null}
              actions={actions}
              cardKey={m.cardKey}
              sessionId={m.sessionId}
              ctxPct={m.ctxPct}
              ctxTokens={m.ctxTokens}
              ctxWindow={m.ctxWindow}
              ctxPctOnly={m.ctxPctOnly}
              ctxLimit={limit}
              whereStopped={m.whereStopped}
              whereStoppedAt={m.whereStoppedAt}
            />
          )
        })}
      </div>
      {openT && (
        <TerminalPanel
          tabs={panelTabs}
          active={openT.id}
          swapped={swapped}
          projects={projects}
          ctxLimit={limit}
          escCloses={!palette && !creating}
          onActivate={actions.open}
          onClosed={panelClosed}
          onCloseFailed={actions.closeFailed}
          onClose={closePanel}
          onCreateNew={(forSplit) => {
            setCreatePreset(undefined)
            setCreatingForSplit(Boolean(forSplit))
            setCreating(true)
          }}
        />
      )}
      {creating && (
        <NewTerminal
          projects={companyId === null ? projects : visibleProjects}
          cards={cards}
          // Chip vale mais que a aba; em "Todos" não há projeto padrão.
          defaultProjectId={typeof sub === 'number' ? sub : typeof tab === 'number' ? tab : null}
          initialPreset={createPreset}
          onCreated={(id) => {
            const forSplit = creatingForSplit
            qc.invalidateQueries({ queryKey: ['terminals'] })
            setCreating(false)
            setCreatingForSplit(false)
            setCreatePreset(undefined)
            if (focusView) actions.focus(id)
            else if (forSplit && open !== null) {
              // Mantém o terminal da esquerda aberto; o novo entra na faixa e no painel direito.
              dispatch({ type: 'tab', tab: 'all' })
              setFilter('all')
            } else setPendingOpen(id)
          }}
          onClose={() => { setCreating(false); setCreatingForSplit(false); setCreatePreset(undefined) }}
        />
      )}
      {palette && (
        <Palette
          targetId={target ? target.id : null}
          targetLabel={target ? agentInfo(target.agent).name + (targetCard ? ' · ' + targetCard : '') : ''}
          agent={target ? target.agent : ''}
          project={targetPid === null ? null : projectById.get(targetPid) ?? null}
          onClose={closePalette}
        />
      )}
    </div>
  )
}
