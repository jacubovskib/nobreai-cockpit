import { memo, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { customTitle, isLive, type TerminalInfo } from '../../api/terminals'
import type { Company, Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { hexToRgba, spaceColor } from '../../app/spaceColor'
import { ProjectTag } from '../../ui/ProjectTag'
import { agentInfo } from '../../ui/agents'
import { AgentIcon } from '../../ui/AgentIcon'
import { LazyTerminalView } from '../../ui/LazyTerminalView'
import type { Status, TerminalHandle } from '../../ui/TerminalView'
import { minutesSince } from '../boardModel'
import { clampH, snapSpan, type Cols, type TileSize } from './gridModel'
import { CTX_DEFAULT_LIMIT, ctxLevel } from './contextLevel'
import { CtxChip, CtxStrip, CtxWarning } from './TileContext'
import { RestartPanel, overlay } from './TileRestart'
import { TileInput } from './TileInput'
import { dropDraft } from './inputDrafts'
import { AccountPicker } from './AccountPicker'
import { AccountSwitchBanner } from './AccountSwitchBanner'
import { CloseConfirm, useCloseTerminal } from './CloseTerminal'
import type { TerminalActivity } from './terminalActivity'
import { selectedStyle } from './selection'
import { SpaceBadge, TerminalStateBadge } from './TerminalStateBadge'

export interface GridTileProps {
  t: TerminalInfo; project: Project | null; projects: Project[]
  company?: Company | null
  activity?: TerminalActivity
  size: TileSize; cols: Cols; simple: boolean
  live: boolean            // ligado pelo orçamento
  focused: boolean
  onFocus(): void          // clique ou foco dentro do tile
  onWake(): void           // clique no corpo em pausa
  onStep(dir: 1 | -1): void; onToggleFull(): void
  onResize(s: TileSize): void          // ao soltar o canto
  onDragStart(): void; onDragOverTile(after: boolean): void; onDropTile(after: boolean): void; onDragEnd(): void
  dropMark: 'before' | 'after' | null
  cardKey?: string         // card efetivo do tile; ausente = t.card_key
  sessionId?: string       // '' ou ausente = sem sessão casada
  ctxPct?: number | null   // inteiro; null ou ausente = sem dado
  ctxTokens?: number; ctxWindow?: number; ctxPctOnly?: boolean
  ctxLimit?: number        // ausente = 80
  whereStopped?: string; whereStoppedAt?: string | null   // "Onde parei" do card da sessão casada
  onOpen?(): void          // abre o terminal no painel grande
  onRestarted?(terminalId: string): void                  // o agente novo abriu no terminal terminalId
  onClosed?(): void        // o DELETE deu certo: o terminal saiu da lista
  onCloseFailed?(): void   // o DELETE falhou: a lista pode estar velha
}

const btn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minWidth: 28, minHeight: 28, padding: '0 8px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const btnDanger: React.CSSProperties = { ...btn, borderColor: '#6b2c2c', color: 'var(--err)' }
const menuItem: React.CSSProperties = { ...btn, justifyContent: 'flex-start', border: 0, width: '100%', minHeight: 34 }

// Estado do gesto de redimensionar: medidas tomadas ao apertar o canto.
interface Gesture { x: number; y: number; w: number; h: number; colW: number; gap: number; last: TileSize }

function GridTileView(p: GridTileProps) {
  const { t, project, projects, size, cols, simple, live, focused } = p
  const withP = useWithProject()
  const root = useRef<HTMLElement>(null)
  const term = useRef<TerminalHandle>(null)
  const gesture = useRef<Gesture | null>(null)
  const [ro, setRo] = useState(true)
  const [status, setStatus] = useState<Status>('conectando')
  const [endedHere, setEndedHere] = useState(false)
  const [menu, setMenu] = useState(false)
  const [hint, setHint] = useState('')
  // Sessão em que o painel abriu: depois de aberto ele não depende mais de canRestart
  // nem do sessionId atual (um /clear troca a sessão do tile).
  const [restartFor, setRestartFor] = useState<string | null>(null)
  const [cleared, setCleared] = useState(false)

  const ended = !isLive(t) || endedHere
  const close = useCloseTerminal({ id: t.id, live: !ended, onClosed: () => p.onClosed?.(), onError: () => p.onCloseFailed?.() })
  const title = customTitle(t)
  const agent = agentInfo(t.agent)
  const card = p.cardKey ?? t.card_key
  const limit = p.ctxLimit ?? CTX_DEFAULT_LIMIT
  const pct = p.ctxPct ?? null
  const showCtx = !ended && pct !== null
  const canRestart = !ended && !!p.sessionId && card !== ''
  const openRestart = () => { setMenu(false); setRestartFor(p.sessionId ?? null) }
  const restartBusy = restartFor !== null || cleared

  // Em pausa o terminal é desmontado: ao ligar de novo abre assistindo.
  useEffect(() => {
    if (live) return
    setRo(true); setStatus('conectando'); setMenu(false); close.cancel()
  }, [live])
  useEffect(() => { if (!live || ended) { setMenu(false); close.cancel() } }, [live, ended])
  // Encerrado, o rascunho da barra não tem mais para onde ir.
  useEffect(() => { if (ended) dropDraft(t.id) }, [ended, t.id])

  // Posição do ponteiro na metade direita do tile = soltar depois dele.
  const isAfter = (clientX: number) => {
    const r = root.current?.getBoundingClientRect()
    return !!r && clientX > r.left + r.width / 2
  }

  const apply = (s: TileSize) => {
    const el = root.current
    if (!el) return
    el.style.height = `${s.h}px`
    el.style.gridColumn = `span ${s.span}`
  }

  const onCornerDown = (e: React.PointerEvent<HTMLButtonElement>) => {
    const el = root.current
    if (!el) return
    e.preventDefault()
    try { e.currentTarget.setPointerCapture?.(e.pointerId) } catch { /* ponteiro sintético */ }
    const rect = el.getBoundingClientRect()
    const grid = el.parentElement
    const gap = grid ? parseFloat(getComputedStyle(grid).columnGap) || 0 : 0
    const colW = grid ? (grid.clientWidth - gap * (cols - 1)) / cols : 0
    gesture.current = { x: e.clientX, y: e.clientY, w: rect.width, h: rect.height || size.h, colW, gap, last: size }
    // Durante o gesto só o CSS muda; o xterm é ajustado uma vez, ao soltar.
    // Se o tile ou o terminal desmontar no meio, a trava some com a view.
    term.current?.holdFit()
  }
  const onCornerMove = (e: React.PointerEvent<HTMLButtonElement>) => {
    const g = gesture.current
    if (!g) return
    // Sem medida de coluna (contêiner sem tamanho), a largura não muda.
    const span = g.colW > 0 ? snapSpan(g.w + e.clientX - g.x, g.colW, g.gap, cols) : size.span
    const next = { span, h: clampH(g.h + e.clientY - g.y) }
    g.last = next
    apply(next)
    setHint(`${next.span} de ${cols} col · ${next.h} px`)
  }
  const onCornerUp = (cancel: boolean) => (e: React.PointerEvent<HTMLButtonElement>) => {
    const g = gesture.current
    if (!g) return
    gesture.current = null
    try { e.currentTarget.releasePointerCapture?.(e.pointerId) } catch { /* já solto */ }
    setHint('')
    if (cancel) { apply(size); term.current?.releaseFit(); return }
    p.onResize(g.last)
    term.current?.releaseFit()
  }

  const stateText = ended
    ? `encerrado${t.exit_code != null ? ` (código ${t.exit_code})` : ''}`
    : null
  const lost = live && !ended && status === 'desconectado'

  const dropShadow = p.dropMark === 'before' ? 'inset 4px 0 0 var(--accent, #6ea8ff)' : p.dropMark === 'after' ? 'inset -4px 0 0 var(--accent, #6ea8ff)' : undefined
  const accent = spaceColor(p.company)
  const act = p.activity
  const borderColor = act === 'waiting'
    ? 'rgba(245, 158, 11, 0.78)'
    : act === 'done'
      ? 'rgba(34, 197, 94, 0.65)'
      : accent ? hexToRgba(accent, 0.38) : 'var(--border)'

  return (
    <section
      ref={root}
      data-tile={t.id}
      data-space-color={accent ?? undefined}
      data-activity={act ?? undefined}
      data-selected={focused ? '1' : undefined}
      className={act === 'waiting' ? 'term-attention-waiting' : undefined}
      aria-label={`${title ? `${title} — ` : ''}Terminal ${agent.name}${card ? ` do card ${card}` : ''}`}
      onClick={p.onFocus}
      onFocus={p.onFocus}
      onDragOver={(e) => { e.preventDefault(); p.onDragOverTile(isAfter(e.clientX)) }}
      onDrop={(e) => { e.preventDefault(); p.onDropTile(isAfter(e.clientX)) }}
      style={{
        gridColumn: `span ${size.span}`, height: size.h, contain: 'layout paint', position: 'relative',
        display: 'flex', flexDirection: 'column', minWidth: 0, borderRadius: 10, background: 'var(--surface, #14171D)',
        borderTop: accent ? `3px solid ${accent}` : `1px solid ${borderColor}`,
        borderRight: `1px solid ${borderColor}`,
        borderBottom: `1px solid ${borderColor}`,
        borderLeft: `1px solid ${borderColor}`,
        boxShadow: dropShadow,
        ...selectedStyle(focused),
      }}
    >
      <header
        data-testid="tile-header"
        draggable
        onDragStart={(e) => {
          e.dataTransfer?.setData?.('text/plain', t.id)
          if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
          p.onDragStart()
        }}
        onDragEnd={p.onDragEnd}
        // Duplo clique em botão, link ou seletor do cabeçalho é desses controles, não abre.
        onDoubleClick={(e) => { if (!(e.target as Element).closest('button, a, select')) p.onOpen?.() }}
        style={{
          display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, padding: '6px 8px',
          borderBottom: '1px solid var(--border)', fontSize: 13,
          background: accent ? hexToRgba(accent, 0.10) : undefined,
          borderRadius: '8px 8px 0 0',
        }}
      >
        <span aria-hidden="true" title="Arrastar para reordenar" style={{ cursor: 'grab', color: 'var(--text-2)' }}>⠿</span>
        {title && <span style={{ fontWeight: 700 }}>{title}</span>}
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 600 }}>
          <AgentIcon agent={t.agent} />
          {agent.name}
        </span>
        {p.company && <SpaceBadge company={p.company} compact />}
        {card
          ? <Link to={withP(`/cards/${card}`)} className="mono">{card}</Link>
          : <span style={{ color: 'var(--text-2)' }}>sem card</span>}
        <AccountPicker terminalId={t.id} account={t.account} agent={t.agent} cardKey={card} />
        {act && act !== 'ended' && <TerminalStateBadge state={act} compact />}
        {showCtx && simple && <CtxChip pct={pct} limit={limit} />}
        {ended
          ? <span role="status" style={{ color: 'var(--text-2)' }}>{stateText}</span>
          : lost
            ? <span role="status" style={{ color: 'var(--warn)' }}>Desconectado</span>
            : <span role="status" style={{ color: 'var(--ok)' }}>{live && status !== 'conectado' ? status : 'ao vivo'}</span>}
        {lost && <button type="button" style={btn} onClick={() => term.current?.reconnect()}>Tentar de novo</button>}
        {!simple && (
          <>
            <ProjectTag project={project} projects={projects} />
            <span style={{ color: 'var(--text-2)' }}>{t.origin}</span>
            <span style={{ color: 'var(--text-2)' }}>há {minutesSince(t.started_at)} min</span>
            <span style={{ color: 'var(--text-2)' }}>{t.clients} {t.clients === 1 ? 'cliente' : 'clientes'}</span>
          </>
        )}
        <span style={{ marginLeft: 'auto', display: 'inline-flex', gap: 4, position: 'relative' }}>
          <button type="button" style={btn} aria-label="Abrir em painel" onClick={() => p.onOpen?.()}>Abrir</button>
          <button type="button" style={btn} aria-label="Diminuir terminal" onClick={() => p.onStep(-1)}>−</button>
          <button type="button" style={btn} aria-label="Aumentar terminal" onClick={() => p.onStep(1)}>+</button>
          <button type="button" style={btn} aria-label="Ocupar a linha toda" onClick={p.onToggleFull}>⤢</button>
          {live && !ended && (
            <button type="button" style={btn} aria-label="Mais ações" aria-haspopup="menu" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>⋯</button>
          )}
          {menu && live && !ended && (
            <div
              role="menu"
              aria-label="Ações do terminal"
              onKeyDown={(e) => { if (e.key === 'Escape') setMenu(false) }}
              style={{ position: 'absolute', top: '100%', right: 0, zIndex: 5, minWidth: 170, padding: 4, borderRadius: 8, border: '1px solid #3A3F4B', background: 'var(--surface, #14171D)' }}
            >
              <button type="button" role="menuitem" style={menuItem} onClick={() => { setMenu(false); term.current?.setReadonly(!ro) }}>
                {ro ? 'Interagir' : 'Somente assistir'}
              </button>
              {canRestart
                ? <button type="button" role="menuitem" style={menuItem} onClick={openRestart}>Limpar e continuar</button>
                : p.sessionId && <button type="button" role="menuitem" style={menuItem} disabled>Limpar e continuar (precisa de um card)</button>}
            </div>
          )}
          <button type="button" style={btn} aria-label="Fechar terminal" disabled={close.busy} onClick={close.request}>×</button>
        </span>
      </header>
      {showCtx && canRestart && !restartBusy && ctxLevel(pct, limit) !== 'ok' && (
        <CtxWarning pct={pct} limit={limit} simple={simple} onClear={openRestart} />
      )}
      {showCtx && !simple && (
        <CtxStrip pct={pct} tokens={p.ctxTokens ?? 0} windowTokens={p.ctxWindow ?? 0} pctOnly={p.ctxPctOnly ?? false} limit={limit} onClear={canRestart && !restartBusy ? openRestart : undefined} />
      )}
      <CloseConfirm s={close} />
      <AccountSwitchBanner terminalId={t.id} sessionId={p.sessionId} cardKey={card} simple={simple} />
      <div style={{ flex: '1 1 auto', minHeight: 0, display: 'flex', position: 'relative' }}>
        {live ? (
          <div data-interactive={ro ? undefined : '1'} style={{ flex: 1, minWidth: 0, padding: 4 }}>
            <LazyTerminalView
              ref={term}
              id={t.id}
              grid
              readonly
              active={focused}
              onMode={setRo}
              onStatus={setStatus}
              onEnded={() => setEndedHere(true)}
            />
          </div>
        ) : (
          <button
            type="button"
            onClick={p.onWake}
            style={{ flex: 1, border: 0, background: 'transparent', color: 'var(--text-2)', font: 'inherit', cursor: 'pointer' }}
          >
            Em pausa. Clique para ligar.
          </button>
        )}
        {restartFor !== null ? (
          <RestartPanel
            key={restartFor}
            sessionId={restartFor}
            whereStopped={p.whereStopped ?? ''}
            whereStoppedAt={p.whereStoppedAt ?? null}
            onDone={(terminalId) => { setRestartFor(null); setCleared(true); if (terminalId) p.onRestarted?.(terminalId) }}
            onCancel={() => setRestartFor(null)}
          />
        ) : cleared && (
          <div style={overlay}>
            <div role="status">Contexto limpo. O agente novo abriu em outro terminal.</div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {live && !ended && <button type="button" style={btnDanger} onClick={close.request}>Fechar este terminal</button>}
              <button type="button" style={btn} onClick={() => setCleared(false)}>Fechar</button>
            </div>
          </div>
        )}
      </div>
      {live && !ended && (
        <TileInput terminalId={t.id} agent={t.agent} agentName={agent.name} cardKey={card} project={project} run={t.origin === 'nobre run'} simple={simple} />
      )}
      {hint && (
        <span role="status" style={{ position: 'absolute', right: 24, bottom: 8, padding: '2px 8px', borderRadius: 6, background: '#000c', fontSize: 12, pointerEvents: 'none' }}>{hint}</span>
      )}
      <button
        type="button"
        aria-label="Redimensionar terminal"
        onPointerDown={onCornerDown}
        onPointerMove={onCornerMove}
        onPointerUp={onCornerUp(false)}
        onPointerCancel={onCornerUp(true)}
        style={{ position: 'absolute', right: 0, bottom: 0, width: 18, height: 18, padding: 0, border: 0, background: 'transparent', color: 'var(--text-2)', cursor: 'nwse-resize', touchAction: 'none', lineHeight: 1 }}
      >◢</button>
    </section>
  )
}

export const GridTile = memo(GridTileView)
