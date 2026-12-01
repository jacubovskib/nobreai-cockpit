import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { isLive, type TerminalInfo } from '../../api/terminals'
import type { Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { ProjectTag } from '../../ui/ProjectTag'
import { agentInfo } from '../../ui/agents'
import { LazyTerminalView } from '../../ui/LazyTerminalView'
import type { Status } from '../../ui/TerminalView'
import { PanelColumn } from './PanelColumn'
import { CtxChip } from './TileContext'
import { TileInput } from './TileInput'
import { inputFor } from './inputRegistry'
import { RUN_MAX_FONT, isRun } from './panelModel'

export interface TerminalPanelProps {
  t: TerminalInfo; project: Project | null; projects: Project[]
  cardKey: string
  ctxPct: number | null; ctxLimit: number
  escCloses: boolean // false enquanto a paleta Ctrl+K está aberta
  onClose(): void
}

const btn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minWidth: 28, minHeight: 28, padding: '0 10px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]'

const query = (q: string) => (typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia(q) : null)

// Abaixo de 900 px a coluna de peças desce para baixo do terminal.
function useNarrow(): boolean {
  const [narrow, setNarrow] = useState(() => query('(max-width: 899.98px)')?.matches ?? false)
  useEffect(() => {
    const m = query('(max-width: 899.98px)')
    if (!m) return
    const on = () => setNarrow(m.matches)
    m.addEventListener?.('change', on)
    return () => m.removeEventListener?.('change', on)
  }, [])
  return narrow
}

export function TerminalPanel({ t, project, projects, cardKey, ctxPct, ctxLimit, escCloses, onClose }: TerminalPanelProps) {
  const withP = useWithProject()
  const narrow = useNarrow()
  const closeBtn = useRef<HTMLButtonElement>(null)
  const [status, setStatus] = useState<Status>('conectando')
  const [endedHere, setEndedHere] = useState(false)
  const [shown, setShown] = useState(false)
  // Encerrado já ao abrir: só assiste, como o nobre run. Fixado na montagem:
  // trocar as props da view no meio a faria reconectar.
  const [endedAtOpen] = useState(() => !isLive(t))

  const run = isRun(t)
  const watch = run || endedAtOpen
  const ended = !isLive(t) || endedHere
  const agent = agentInfo(t.agent)
  const reduced = query('(prefers-reduced-motion: reduce)')?.matches ?? false

  // Foco de antes de abrir: volta para lá ao fechar (se o elemento ainda existe).
  const before = useRef<Element | null>(typeof document === 'undefined' ? null : document.activeElement)
  useEffect(() => () => {
    const el = before.current
    if (el instanceof HTMLElement && el.isConnected) el.focus()
  }, [])
  const root = useRef<HTMLDivElement>(null)

  // aria-modal não prende o Tab sozinho: o foco volta ao outro extremo do diálogo.
  // Dentro do terminal interativo o Tab é do agente.
  const onTab = (e: React.KeyboardEvent) => {
    if (e.key !== 'Tab' || !root.current) return
    if (e.target instanceof Element && e.target.closest('[data-interactive="1"]')) return
    const items = Array.from(root.current.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((el) => el.tabIndex >= 0)
    if (items.length === 0) return
    const first = items[0]
    const lastEl = items[items.length - 1]
    const cur = document.activeElement
    if (e.shiftKey && (cur === first || !root.current.contains(cur))) { e.preventDefault(); lastEl.focus() }
    else if (!e.shiftKey && (cur === lastEl || !root.current.contains(cur))) { e.preventDefault(); first.focus() }
  }

  // Entra de baixo para cima: o primeiro quadro nasce deslocado.
  useEffect(() => {
    if (reduced) { setShown(true); return }
    const id = requestAnimationFrame(() => setShown(true))
    return () => cancelAnimationFrame(id)
  }, [reduced])

  // Foco na barra (registrada pelos efeitos dos filhos, que rodam antes deste);
  // sem barra, no Fechar.
  useEffect(() => {
    const h = inputFor(t.id)
    if (h) h.focus()
    else closeBtn.current?.focus()
  }, [])

  // Esc na janela: o foco pode estar no body. Esc de terminal interativo é do
  // agente, e a lista do # já tratou (preventDefault) o Esc que a fechou.
  const onKey = useRef<(e: KeyboardEvent) => void>(() => {})
  onKey.current = (e) => {
    if (e.key !== 'Escape' || e.isComposing || e.defaultPrevented || !escCloses) return
    if (e.target instanceof Element && e.target.closest('[data-interactive="1"]')) return
    e.preventDefault()
    onClose()
  }
  useEffect(() => {
    const h = (e: KeyboardEvent) => onKey.current(e)
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [])

  const lost = !ended && status === 'desconectado'
  const stateText = ended
    ? `encerrado${t.exit_code != null ? ` (código ${t.exit_code})` : ''}`
    : lost ? 'Desconectado' : status === 'reconectando' ? 'reconectando' : 'ao vivo'
  const stateColor = ended ? 'var(--text-2)' : lost ? 'var(--warn)' : 'var(--ok)'

  return (
    <>
      {/* Fundo irmão do diálogo, não filho: o transform do diálogo prenderia um
          fixed dentro dele, e o fundo precisa cobrir também a faixa do topo. */}
      <div data-testid="painel-fundo" aria-hidden="true" onClick={onClose} style={{ position: 'fixed', inset: 0, zIndex: 39, background: 'rgba(0,0,0,.5)' }} />
      <div
        ref={root}
        onKeyDown={onTab}
        role="dialog"
        aria-modal="true"
        aria-label={`Terminal ${agent.name}`}
        style={{
          position: 'fixed', left: 0, right: 0, bottom: 0, top: 48, zIndex: 40, display: 'flex', flexDirection: 'column',
          background: 'var(--surface, #14171D)', borderTop: '1px solid var(--border)',
          transform: shown ? 'translateY(0)' : 'translateY(100%)',
          transition: reduced ? 'none' : 'transform 180ms ease-out',
        }}
      >
        <header style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, padding: '8px 12px', borderBottom: '1px solid var(--border)', fontSize: 13 }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 600 }}>
            <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="4" fill={agent.color} /></svg>
            {agent.name}
          </span>
          <ProjectTag project={project} projects={projects} />
          {cardKey
            ? <Link to={withP(`/cards/${cardKey}`)} className="mono">{cardKey}</Link>
            : <span style={{ color: 'var(--text-2)' }}>sem card</span>}
          <span role="status" style={{ color: stateColor }}>{stateText}</span>
          {!ended && ctxPct !== null && <CtxChip pct={ctxPct} limit={ctxLimit} />}
          <button ref={closeBtn} type="button" style={{ ...btn, marginLeft: 'auto' }} onClick={onClose}>Fechar</button>
        </header>
        <div
          style={{
            flex: '1 1 auto', minHeight: 0, display: 'grid', gap: 0,
            gridTemplateColumns: narrow ? 'minmax(0, 1fr)' : 'minmax(0, 4fr) minmax(220px, 1fr)',
            gridTemplateRows: narrow ? 'minmax(0, 1fr) auto' : 'minmax(0, 1fr)',
          }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0 }}>
            <div data-interactive={watch ? undefined : '1'} style={{ flex: '1 1 auto', minHeight: 0, minWidth: 0, display: 'flex', padding: 4 }}>
              <div style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
                <LazyTerminalView
                  id={t.id}
                  grid
                  active
                  readonly={watch ? true : undefined}
                  fitOnOpen={watch ? undefined : true}
                  restoreOnClose={watch ? undefined : true}
                  maxFont={watch ? RUN_MAX_FONT : undefined}
                  onStatus={setStatus}
                  onEnded={() => setEndedHere(true)}
                />
              </div>
            </div>
            {!ended && (
              <TileInput terminalId={t.id} agent={t.agent} agentName={agent.name} cardKey={cardKey} project={project} run={run} simple={false} />
            )}
          </div>
          <div style={{ minHeight: 0, minWidth: 0, borderLeft: narrow ? 0 : '1px solid var(--border)', borderTop: narrow ? '1px solid var(--border)' : 0, display: 'flex', maxHeight: narrow ? '30vh' : undefined }}>
            <div style={{ flex: 1, minHeight: 0, minWidth: 0, display: 'flex', flexDirection: 'column' }}>
              <PanelColumn terminalId={t.id} agent={t.agent} project={project} cardKey={cardKey} ended={ended} />
            </div>
          </div>
        </div>
      </div>
    </>
  )
}
