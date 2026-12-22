import { useEffect, useRef, useState, type RefObject } from 'react'
import { Link } from 'react-router-dom'
import { customTitle, isLive, type TerminalInfo } from '../../api/terminals'
import type { Company, Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { hexToRgba, spaceColor } from '../../app/spaceColor'
import { ProjectTag } from '../../ui/ProjectTag'
import { agentInfo } from '../../ui/agents'
import { AgentIcon } from '../../ui/AgentIcon'
import { LazyTerminalView } from '../../ui/LazyTerminalView'
import type { Status } from '../../ui/TerminalView'
import { CloseConfirm, useCloseTerminal } from './CloseTerminal'
import { AccountPicker } from './AccountPicker'
import { AccountSwitchBanner } from './AccountSwitchBanner'
import { PanelColumn } from './PanelColumn'
import { CtxChip } from './TileContext'
import { TileInput } from './TileInput'
import { inputFor } from './inputRegistry'
import { RUN_MAX_FONT, isRun } from './panelModel'
import { ACTIVITY_META, type TerminalActivity } from './terminalActivity'
import { selectedStyle } from './selection'
import { SpaceBadge, TerminalStateBadge } from './TerminalStateBadge'

export interface PanelTab {
  t: TerminalInfo; label: string; project: Project | null; company?: Company | null
  activity?: TerminalActivity; cardKey: string; sessionId?: string; ctxPct: number | null
}
export interface TerminalPanelProps {
  tabs: PanelTab[]; active: string; projects: Project[]; ctxLimit: number
  swapped?: { from: string; to: string }[]
  escCloses: boolean // false enquanto a paleta Ctrl+K está aberta
  onActivate(id: string): void
  onClosed(id: string): void // DELETE ok
  onCloseFailed(id: string): void // DELETE falhou: a lista pode estar velha
  onClose(): void // fecha o painel
  onCreateNew?: (forSplit?: boolean) => void // cria um novo terminal com o painel aberto
}

// O que o corpo do terminal ativo informa ao cabeçalho e à aba.
interface BodyState { id: string; status: Status; endedHere: boolean }

const btn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 5, minWidth: 28, minHeight: 28, padding: '0 10px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const btnOn: React.CSSProperties = { ...btn, background: '#222836', borderColor: '#4E6AA8' }

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]'

const query = (q: string) => (typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia(q) : null)

// Abaixo de 900 px a coluna de peças desce para baixo do terminal (e o split empilha).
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

// Confirmação do × de uma aba. Montado por clique no ×: pede o fechamento ao
// montar (encerrado fecha direto; vivo pergunta). Leva o rótulo da aba: a
// confirmação fica abaixo da faixa, longe do × que a abriu.
function TabCloser({ id, label, live, onClosed, onCancel, onBusy, onError }: {
  id: string; label: string; live: boolean
  onClosed(id: string): void; onCancel(): void; onBusy(id: string, busy: boolean): void; onError(id: string, message: string): void
}) {
  const s = useCloseTerminal({ id, live, onClosed: () => onClosed(id), onBusy: (b) => onBusy(id, b), onError: (m) => onError(id, m) })
  useEffect(() => { s.request() }, [])
  // Agente que sai sozinho com a pergunta aberta: não há mais o que confirmar (como no tile).
  useEffect(() => { if (!live && s.confirming) { s.cancel(); onCancel() } }, [live])
  if (!s.confirming && !s.error) return null
  return (
    <div data-testid="fechar-aba" data-tab-id={id} style={{ display: 'flex', alignItems: 'stretch' }}>
      <span style={{ display: 'flex', alignItems: 'center', padding: '6px 0 6px 12px', fontSize: 13, fontWeight: 600, borderBottom: '1px solid var(--border)' }}>{label}</span>
      <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column' }}>
        <CloseConfirm s={{ ...s, cancel() { s.cancel(); onCancel() } }} />
      </div>
    </div>
  )
}

export function TerminalPanel({ tabs, active, projects, ctxLimit, swapped = [], escCloses, onActivate, onClosed, onCloseFailed, onClose, onCreateNew }: TerminalPanelProps) {
  const withP = useWithProject()
  const narrow = useNarrow()
  const closeBtn = useRef<HTMLButtonElement>(null)
  const strip = useRef<HTMLDivElement>(null)
  const [shown, setShown] = useState(false)
  const [body, setBody] = useState<BodyState | null>(null)
  const [secondaryBody, setSecondaryBody] = useState<BodyState | null>(null)
  // Barra lateral de Busca & Peças: recolhida por padrão, expande sob demanda.
  const [sidebarOpen, setSidebarOpen] = useState(false)
  // Modo lado a lado (2 terminais abertos simultaneamente).
  const [splitOpen, setSplitOpen] = useState(false)
  const [secondaryId, setSecondaryId] = useState<string | null>(null)
  const [focusedPane, setFocusedPane] = useState<'primary' | 'secondary'>('primary')

  useEffect(() => {
    if (swapped.length === 0) return
    setSecondaryId((cur) => {
      if (!cur) return cur
      const hit = swapped.find((w) => w.from === cur)
      return hit ? hit.to : cur
    })
  }, [swapped])

  // Aba com o × pedido; n remonta a confirmação a cada clique (tentar de novo).
  const [closing, setClosing] = useState<{ id: string; n: number } | null>(null)
  // Abas com o DELETE em andamento: o × delas fica desligado até o pedido
  // acabar, mesmo que outro × tenha remontado a confirmação.
  const [busy, setBusy] = useState<ReadonlySet<string>>(() => new Set())
  // Último erro de fechar por aba: sobrevive à confirmação ir para outra aba.
  const [errors, setErrors] = useState<ReadonlyMap<string, string>>(() => new Map())
  const setError = (id: string, msg: string | null) => setErrors((c) => {
    if (msg === null && !c.has(id)) return c
    const n = new Map(c)
    if (msg === null) n.delete(id)
    else n.set(id, msg)
    return n
  })
  // Ordem dos pedidos e das falhas: um sucesso só apaga os erros registrados
  // antes de o pedido dele começar (a falha de um DELETE paralelo fica).
  const tick = useRef(0)
  const startedAt = useRef(new Map<string, number>())
  const errAt = useRef(new Map<string, number>())
  // Tira a confirmação (Cancelar, Esc, agente que saiu) e o erro dela.
  const dismiss = (id: string) => { setClosing(null); setError(id, null) }
  // A troca veio das setas: o foco fica na faixa, não vai para a barra do corpo novo.
  const keyNav = useRef(false)

  const cur = tabs.find((x) => x.t.id === active) ?? tabs[0]
  const t = cur.t
  // Segundo terminal no modo lado a lado (nunca repete o primário).
  const effectiveSecondaryId = secondaryId ? (swapped.find((w) => w.from === secondaryId)?.to ?? secondaryId) : null
  const secondaryTab = splitOpen
    ? (tabs.find((x) => x.t.id === effectiveSecondaryId && x.t.id !== t.id)
      ?? tabs.find((x) => x.t.id !== t.id && isLive(x.t))
      ?? tabs.find((x) => x.t.id !== t.id)
      ?? null)
    : null
  const effectiveFocusedPane: 'primary' | 'secondary' = splitOpen && secondaryTab ? focusedPane : 'primary'
  const sidebarTarget = effectiveFocusedPane === 'secondary' && secondaryTab ? secondaryTab : cur

  // O que o corpo informou vale só para o terminal dele (o corpo novo ainda não falou).
  const status = body?.id === t.id ? body.status : 'conectando'
  const endedHere = (id: string) => (body?.id === id && body.endedHere) || (secondaryBody?.id === id && secondaryBody.endedHere)
  const ended = !isLive(t) || endedHere(t.id)
  const sidebarTargetEnded = !isLive(sidebarTarget.t) || endedHere(sidebarTarget.t.id)
  const agent = agentInfo(t.agent)
  const reduced = query('(prefers-reduced-motion: reduce)')?.matches ?? false
  const closingTab = closing && tabs.find((x) => x.t.id === closing.id)
  // Erros de abas cuja confirmação não está montada (a montada mostra o seu).
  const staleErrors = tabs.filter((x) => x.t.id !== closingTab?.t.id && errors.has(x.t.id))
  const activeId = useRef(t.id)
  activeId.current = t.id
  const focusActiveTab = () => strip.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus()
  // O foco está em algo da aba que vai sair (aba, × ou confirmação) ou já caiu no body.
  const focusLeaving = (id: string) => {
    const el = document.activeElement
    if (!el || el === document.body) return true
    return el.closest('[data-tab-id]')?.getAttribute('data-tab-id') === id
  }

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
    const curEl = document.activeElement
    if (e.shiftKey && (curEl === first || !root.current.contains(curEl))) { e.preventDefault(); lastEl.focus() }
    else if (!e.shiftKey && (curEl === lastEl || !root.current.contains(curEl))) { e.preventDefault(); first.focus() }
  }

  // Entra de baixo para cima: o primeiro quadro nasce deslocado.
  useEffect(() => {
    if (reduced) { setShown(true); return }
    const id = requestAnimationFrame(() => setShown(true))
    return () => cancelAnimationFrame(id)
  }, [reduced])

  // Depois do foco do corpo novo (efeito do filho, roda antes): troca pelas
  // setas devolve o foco à aba ativa.
  useEffect(() => {
    if (!keyNav.current) return
    keyNav.current = false
    focusActiveTab()
  }, [t.id])

  // Aba que sai da lista sem passar pelo × daqui (404, fechada em outro lugar,
  // expirou) leva junto o elemento focado: o foco cai no body e volta à aba
  // ativa. Roda depois do foco do corpo novo (quando quem saiu era a ativa).
  const ids = tabs.map((x) => x.t.id).join('\n')
  const prevIds = useRef(ids)
  useEffect(() => {
    if (prevIds.current === ids) return
    prevIds.current = ids
    const el = document.activeElement
    if (!el || el === document.body) focusActiveTab()
  }, [ids])

  // Faixa com rolagem: ao abrir, ao trocar de aba e quando a posição da ativa
  // muda (abas entram ou saem antes dela), a ativa (com o ×) entra na vista.
  // Mexe só no scrollLeft da faixa, o mínimo: nada de scrollIntoView, que
  // rolaria os ancestrais e a página de trás durante a animação de entrada.
  // Fechar abas depois da ativa não traz a faixa de volta.
  const activeIndex = tabs.findIndex((x) => x.t.id === t.id)
  useEffect(() => {
    const s = strip.current
    const el = s?.querySelector<HTMLElement>('[data-tab-id][data-active="1"]')
    if (!s || !el) return
    const left = el.offsetLeft
    const right = left + el.offsetWidth
    if (left < s.scrollLeft) s.scrollLeft = left
    else if (right > s.scrollLeft + s.clientWidth) s.scrollLeft = right - s.clientWidth
  }, [t.id, activeIndex])

  // Esc na janela: o foco pode estar no body. Esc de terminal interativo é do
  // agente, e a lista do # já tratou (preventDefault) o Esc que a fechou.
  const onKey = useRef<(e: KeyboardEvent) => void>(() => {})
  onKey.current = (e) => {
    if (e.key !== 'Escape' || e.isComposing || e.defaultPrevented || !escCloses) return
    if (e.target instanceof Element && e.target.closest('[data-interactive="1"]')) return
    e.preventDefault()
    // Com a confirmação (ou o erro) do × aberta, o Esc só a tira. Com o
    // pedido já correndo não há o que cancelar.
    if (closingTab && !busy.has(closingTab.t.id)) dismiss(closingTab.t.id)
    else onClose()
  }
  useEffect(() => {
    const h = (e: KeyboardEvent) => onKey.current(e)
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [])

  // ←/→ com o foco na faixa: aba anterior/seguinte, dando a volta.
  const onStripKey = (e: React.KeyboardEvent) => {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return
    const i = tabs.findIndex((x) => x.t.id === t.id)
    const next = tabs[(i + (e.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length]
    e.preventDefault()
    if (next.t.id === t.id) return
    keyNav.current = true
    onActivate(next.t.id)
  }

  const toggleSplit = () => {
    if (splitOpen) {
      setSplitOpen(false)
      setSecondaryId(null)
      setFocusedPane('primary')
      return
    }
    const other = tabs.find((x) => x.t.id !== t.id && isLive(x.t)) ?? tabs.find((x) => x.t.id !== t.id) ?? null
    setSecondaryId(other ? other.t.id : null)
    setSplitOpen(true)
  }

  const selectPrimary = (nextId: string) => {
    if (nextId === t.id) return
    if (splitOpen && secondaryTab && nextId === secondaryTab.t.id) {
      setSecondaryId(t.id)
    }
    onActivate(nextId)
  }

  const selectSecondary = (nextId: string) => {
    if (secondaryTab && nextId === secondaryTab.t.id) return
    if (nextId === t.id) {
      if (secondaryTab) onActivate(secondaryTab.t.id)
      setSecondaryId(t.id)
      return
    }
    setSecondaryId(nextId)
  }

  const swapPanes = () => {
    if (!secondaryTab) return
    const prevPrimary = t.id
    const prevSecondary = secondaryTab.t.id
    setSecondaryId(prevPrimary)
    onActivate(prevSecondary)
  }

  const onTabClick = (clickedId: string) => {
    if (splitOpen && effectiveFocusedPane === 'secondary') {
      selectSecondary(clickedId)
    } else {
      selectPrimary(clickedId)
    }
  }

  const lost = !ended && status === 'desconectado'
  const stateText = ended
    ? `encerrado${t.exit_code != null ? ` (código ${t.exit_code})` : ''}`
    : lost ? 'Desconectado' : status === 'reconectando' ? 'reconectando' : 'ao vivo'
  const stateColor = ended ? 'var(--text-2)' : lost ? 'var(--warn)' : 'var(--ok)'

  const secEnded = secondaryTab ? (!isLive(secondaryTab.t) || endedHere(secondaryTab.t.id)) : false
  const secStatus = secondaryTab && secondaryBody?.id === secondaryTab.t.id ? secondaryBody.status : 'conectando'
  const secStateText = secondaryTab
    ? (secEnded ? 'encerrado' : secStatus === 'desconectado' ? 'Desconectado' : secStatus === 'reconectando' ? 'reconectando' : 'ao vivo')
    : ''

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
        aria-label={`Terminal ${cur.label}`}
        style={{
          position: 'fixed', left: 0, right: 0, bottom: 0, top: 48, zIndex: 40, display: 'flex', flexDirection: 'column',
          background: 'var(--surface, #14171D)', borderTop: '1px solid var(--border)',
          transform: shown ? 'translateY(0)' : 'translateY(100%)',
          transition: reduced ? 'none' : 'transform 180ms ease-out',
        }}
      >
        <header
          style={{
            display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, padding: '8px 12px',
            borderBottom: '1px solid var(--border)', fontSize: 13,
            borderTop: spaceColor(cur.company) ? `3px solid ${spaceColor(cur.company)}` : undefined,
            background: spaceColor(cur.company) ? hexToRgba(spaceColor(cur.company)!, 0.10) : undefined,
          }}
        >
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 600 }}>
            <AgentIcon agent={t.agent} />
            {/* Sem título do usuário o rótulo repetiria o card do link ao lado. */}
            {customTitle(t) ? cur.label : agent.name}
          </span>
          {cur.company && <SpaceBadge company={cur.company} />}
          <ProjectTag project={cur.project} projects={projects} />
          {cur.cardKey
            ? <Link to={withP(`/cards/${cur.cardKey}`)} className="mono">{cur.cardKey}</Link>
            : <span style={{ color: 'var(--text-2)' }}>sem card</span>}
          <AccountPicker terminalId={t.id} account={t.account} agent={t.agent} cardKey={cur.cardKey} />
          {cur.activity && cur.activity !== 'ended' && <TerminalStateBadge state={cur.activity} />}
          <span role="status" style={{ color: stateColor }}>{stateText}</span>
          {!ended && cur.ctxPct !== null && <CtxChip pct={cur.ctxPct} limit={ctxLimit} />}

          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, marginLeft: 'auto', flexWrap: 'wrap' }}>
            {onCreateNew && (
              <button type="button" style={btn} onClick={() => onCreateNew(false)}>
                + Novo terminal
              </button>
            )}
            <button
              type="button"
              aria-pressed={splitOpen}
              style={splitOpen ? btnOn : btn}
              onClick={toggleSplit}
            >
              {splitOpen ? '1 terminal' : 'Lado a lado'}
            </button>
            <button
              type="button"
              aria-expanded={sidebarOpen}
              aria-controls="painel-pecas"
              style={sidebarOpen ? btnOn : btn}
              onClick={() => setSidebarOpen((v) => !v)}
            >
              {sidebarOpen ? 'Recolher busca ›' : 'Buscar / Peças ‹'}
            </button>
            <button ref={closeBtn} type="button" style={btn} onClick={onClose}>Fechar</button>
          </div>
        </header>
        <div ref={strip} role="tablist" aria-label="Terminais" onKeyDown={onStripKey} style={{ position: 'relative', display: 'flex', gap: 6, padding: '6px 8px', overflowX: 'auto', borderBottom: '1px solid var(--border)', fontSize: 13 }}>
          {tabs.map((x) => {
            const on = x.t.id === t.id
            const onRight = splitOpen && secondaryTab?.t.id === x.t.id
            const off = !isLive(x.t) || endedHere(x.t.id)
            const accent = spaceColor(x.company)
            const act = x.activity
            const tabBorder = act === 'waiting'
              ? 'rgba(245, 158, 11, 0.85)'
              : act === 'done' && !on
                ? 'rgba(34, 197, 94, 0.7)'
                : on
                  ? (accent ? hexToRgba(accent, 0.75) : '#4A505D')
                  : onRight
                    ? (accent ? hexToRgba(accent, 0.55) : '#38517A')
                    : accent ? hexToRgba(accent, 0.30) : 'transparent'
            const tabBg = accent
              ? hexToRgba(accent, on ? 0.24 : onRight ? 0.16 : 0.08)
              : on ? '#2A2F3A' : onRight ? '#1A2232' : 'transparent'
            const tipParts = [x.label, x.company ? `Espaço: ${x.company.name}` : '', act ? ACTIVITY_META[act].label : ''].filter(Boolean)
            return (
              <span
                key={x.t.id}
                data-tab-id={x.t.id}
                data-active={on ? '1' : undefined}
                data-space-color={accent ?? undefined}
                data-activity={act ?? undefined}
                className={act === 'waiting' ? 'term-attention-waiting' : undefined}
                style={{
                  display: 'inline-flex', alignItems: 'center', flex: '0 0 auto', borderRadius: 6,
                  borderTop: accent ? `3px solid ${accent}` : `1px solid ${tabBorder}`,
                  borderRight: `1px solid ${tabBorder}`,
                  borderBottom: `1px solid ${tabBorder}`,
                  borderLeft: `1px solid ${tabBorder}`,
                  background: tabBg,
                  ...selectedStyle(on),
                }}
              >
                <button
                  type="button"
                  role="tab"
                  aria-selected={on}
                  tabIndex={on ? 0 : -1}
                  title={tipParts.join(' · ')}
                  onClick={() => onTabClick(x.t.id)}
                  style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minHeight: 28, padding: '0 4px 0 8px', border: 0, background: 'transparent', font: 'inherit', cursor: 'pointer', color: off ? 'var(--text-2)' : 'var(--text)' }}
                >
                  {accent && (
                    <span
                      aria-hidden="true"
                      style={{ width: 7, height: 7, borderRadius: '50%', background: accent, flexShrink: 0 }}
                    />
                  )}
                  <AgentIcon agent={x.t.agent} size={12} />
                  <span style={{ maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{x.label}</span>
                  {act && (act === 'waiting' || act === 'working' || act === 'done') && (
                    <>{' '}<TerminalStateBadge state={act} compact /></>
                  )}
                  {act === 'idle' && (
                    <span
                      data-terminal-state="idle"
                      title="Idle"
                      aria-hidden="true"
                      style={{ width: 6, height: 6, borderRadius: '50%', background: '#8B949E', opacity: 0.7, flexShrink: 0 }}
                    />
                  )}
                  {off && act !== 'done' && <>{' '}<span style={{ fontSize: 12 }}>encerrado</span></>}
                </button>
                <button
                  type="button"
                  aria-label={`Fechar terminal ${x.label}`}
                  disabled={busy.has(x.t.id)}
                  onClick={() => setClosing((c) => ({ id: x.t.id, n: (c?.n ?? 0) + 1 }))}
                  style={{ ...btn, minWidth: 24, minHeight: 24, padding: '0 6px', border: 0 }}
                >×</button>
              </span>
            )
          })}
        </div>
        {closing && closingTab && (
          <TabCloser
            key={`${closing.id}:${closing.n}`}
            id={closing.id}
            label={closingTab.label}
            live={isLive(closingTab.t) && !endedHere(closing.id)}
            onClosed={(id) => {
              // Um DELETE que termina depois de outro × não tira a confirmação nova.
              setClosing((c) => (c?.id === id ? null : c))
              // Deu certo: as linhas de erro de antes do pedido (desta ou de
              // outras abas) ficaram velhas; a lista recarrega e quem falhou
              // ainda tem o ×. Falha que chegou durante o pedido fica.
              const since = startedAt.current.get(id) ?? 0
              setErrors((c) => {
                const n = new Map([...c].filter(([k]) => (errAt.current.get(k) ?? 0) > since))
                return n.size === c.size ? c : n
              })
              // Fechou outra aba: o foco não cai no body quando o × (ou a
              // confirmação) some. Foco em outro lugar (corpo, confirmação de
              // outra aba) fica onde está.
              if (id !== activeId.current && focusLeaving(id)) focusActiveTab()
              onClosed(id)
            }}
            onCancel={() => dismiss(closing.id)}
            onBusy={(id, b) => {
              if (b) { startedAt.current.set(id, ++tick.current); setError(id, null) }
              setBusy((c) => {
                const n = new Set(c)
                if (b) n.add(id)
                else n.delete(id)
                return n
              })
            }}
            onError={(id, msg) => { errAt.current.set(id, ++tick.current); setError(id, msg); onCloseFailed(id) }}
          />
        )}
        {staleErrors.map((x) => (
          <p key={x.t.id} role="alert" style={{ margin: 0, padding: '6px 12px', fontSize: 13, color: 'var(--err)', borderBottom: '1px solid var(--border)' }}>
            {x.label}: {errors.get(x.t.id)}
          </p>
        ))}

        {/* Área principal: 1 ou 2 terminais + coluna recolhível de Busca & Peças */}
        <div
          style={{
            flex: '1 1 auto', minHeight: 0, display: 'grid', gap: 0,
            gridTemplateColumns: !sidebarOpen
              ? 'minmax(0, 1fr)'
              : narrow ? 'minmax(0, 1fr)' : 'minmax(0, 4fr) minmax(240px, 1fr)',
            gridTemplateRows: !sidebarOpen
              ? 'minmax(0, 1fr)'
              : narrow ? 'minmax(0, 1fr) auto' : 'minmax(0, 1fr)',
          }}
        >
          <div
            data-testid={splitOpen ? 'split-panes' : 'single-pane'}
            style={{
              minHeight: 0, minWidth: 0, display: 'grid', gap: 0,
              gridTemplateColumns: splitOpen && !narrow ? 'minmax(0, 1fr) minmax(0, 1fr)' : 'minmax(0, 1fr)',
              gridTemplateRows: splitOpen && narrow ? 'minmax(0, 1fr) minmax(0, 1fr)' : 'minmax(0, 1fr)',
            }}
          >
            {/* Painel Esquerdo (Primário) */}
            <div
              data-testid="pane-primary"
              onMouseDown={() => setFocusedPane('primary')}
              style={{
                display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0,
                borderTop: splitOpen ? `2px solid ${effectiveFocusedPane === 'primary' ? '#4E6AA8' : 'transparent'}` : undefined,
              }}
            >
              {splitOpen && (
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, padding: '4px 8px', borderBottom: '1px solid var(--border)', background: '#11141B', fontSize: 12 }}>
                  <AgentIcon agent={t.agent} size={13} />
                  <select
                    aria-label="Terminal da esquerda"
                    value={t.id}
                    onChange={(e) => selectPrimary(e.target.value)}
                    style={{ font: 'inherit', fontSize: 12, padding: '2px 6px', borderRadius: 6, border: '1px solid #3A3F4B', background: '#14171D', color: 'var(--text)', maxWidth: 220 }}
                  >
                    {tabs.map((x) => <option key={x.t.id} value={x.t.id}>{x.label}</option>)}
                  </select>
                  <span style={{ color: stateColor }}>{stateText}</span>
                  {cur.cardKey && <Link to={withP(`/cards/${cur.cardKey}`)} className="mono" style={{ marginLeft: 'auto' }}>{cur.cardKey}</Link>}
                </div>
              )}
              <PanelBody key={t.id} tab={cur} fallback={closeBtn} autoFocus onState={setBody} />
            </div>

            {/* Painel Direito (Secundário — somente no modo lado a lado) */}
            {splitOpen && (
              <div
                data-testid="pane-secondary"
                onMouseDown={() => setFocusedPane('secondary')}
                style={{
                  display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0,
                  borderLeft: narrow ? 0 : '1px solid var(--border)',
                  borderTop: narrow
                    ? '1px solid var(--border)'
                    : `2px solid ${effectiveFocusedPane === 'secondary' ? '#4E6AA8' : 'transparent'}`,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, padding: '4px 8px', borderBottom: '1px solid var(--border)', background: '#11141B', fontSize: 12 }}>
                  {secondaryTab ? (
                    <>
                      <AgentIcon agent={secondaryTab.t.agent} size={13} />
                      <select
                        aria-label="Terminal da direita"
                        value={secondaryTab.t.id}
                        onChange={(e) => selectSecondary(e.target.value)}
                        style={{ font: 'inherit', fontSize: 12, padding: '2px 6px', borderRadius: 6, border: '1px solid #3A3F4B', background: '#14171D', color: 'var(--text)', maxWidth: 220 }}
                      >
                        {tabs.map((x) => <option key={x.t.id} value={x.t.id}>{x.label}</option>)}
                      </select>
                      <span style={{ color: secEnded ? 'var(--text-2)' : 'var(--ok)' }}>{secStateText}</span>
                      {secondaryTab.cardKey && <Link to={withP(`/cards/${secondaryTab.cardKey}`)} className="mono">{secondaryTab.cardKey}</Link>}
                      <AccountPicker terminalId={secondaryTab.t.id} account={secondaryTab.t.account} agent={secondaryTab.t.agent} cardKey={secondaryTab.cardKey} />
                    </>
                  ) : (
                    <span style={{ color: 'var(--text-2)' }}>Segundo terminal</span>
                  )}
                  <div style={{ display: 'inline-flex', gap: 4, marginLeft: 'auto' }}>
                    {secondaryTab && (
                      <button type="button" aria-label="Trocar lados" title="Trocar lados" style={{ ...btn, minHeight: 22, padding: '0 6px', fontSize: 12 }} onClick={swapPanes}>⇄</button>
                    )}
                    <button
                      type="button"
                      aria-label="Fechar divisão"
                      title="Fechar divisão"
                      style={{ ...btn, minHeight: 22, padding: '0 6px', fontSize: 12 }}
                      onClick={() => { setSplitOpen(false); setSecondaryId(null); setFocusedPane('primary') }}
                    >×</button>
                  </div>
                </div>
                {secondaryTab ? (
                  <PanelBody key={secondaryTab.t.id} tab={secondaryTab} fallback={closeBtn} autoFocus={false} onState={setSecondaryBody} />
                ) : (
                  <div style={{ flex: 1, display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 10, padding: 20, color: 'var(--text-2)', textAlign: 'center' }}>
                    <p style={{ margin: 0, fontSize: 13.5 }}>Só há um terminal aberto no momento.</p>
                    {onCreateNew && (
                      <button type="button" style={btnOn} onClick={() => onCreateNew(true)}>
                        + Criar segundo terminal
                      </button>
                    )}
                  </div>
                )}
              </div>
            )}
          </div>

          {sidebarOpen && (
            <div
              id="painel-pecas"
              style={{
                minHeight: 0, minWidth: 0,
                borderLeft: narrow ? 0 : '1px solid var(--border)',
                borderTop: narrow ? '1px solid var(--border)' : 0,
                display: 'flex', maxHeight: narrow ? '35vh' : undefined,
              }}
            >
              <div style={{ flex: 1, minHeight: 0, minWidth: 0, display: 'flex', flexDirection: 'column' }}>
                <PanelColumn
                  terminalId={sidebarTarget.t.id}
                  agent={sidebarTarget.t.agent}
                  project={sidebarTarget.project}
                  cardKey={sidebarTarget.cardKey}
                  ended={sidebarTargetEnded}
                  autoFocusSearch
                  onCollapse={() => setSidebarOpen(false)}
                />
              </div>
            </div>
          )}
        </div>
      </div>
    </>
  )
}

// Corpo de um terminal (view + barra de entrada). Remontado por id: a view
// que sai devolve o tamanho do PTY; a que entra ajusta ao painel.
function PanelBody({ tab, fallback, autoFocus, onState }: {
  tab: PanelTab
  fallback: RefObject<HTMLButtonElement | null>
  autoFocus: boolean
  onState(s: BodyState): void
}) {
  const { t, project, cardKey, sessionId } = tab
  const [status, setStatus] = useState<Status>('conectando')
  const [endedHere, setEndedHere] = useState(false)
  // Encerrado já ao abrir: só assiste, como o nobre run. Fixado na montagem:
  // trocar as props da view no meio a faria reconectar.
  const [endedAtOpen] = useState(() => !isLive(t))

  const run = isRun(t)
  const watch = run || endedAtOpen
  const ended = !isLive(t) || endedHere
  const agent = agentInfo(t.agent)

  useEffect(() => { onState({ id: t.id, status, endedHere }) }, [t.id, status, endedHere])

  // Foco na barra (registrada pelos efeitos dos filhos, que rodam antes deste);
  // sem barra, no Fechar (somente no painel primário).
  useEffect(() => {
    if (!autoFocus) return
    const h = inputFor(t.id)
    if (h) h.focus()
    else fallback.current?.focus()
  }, [])

  return (
    <div style={{ flex: '1 1 auto', display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0 }}>
      <AccountSwitchBanner terminalId={t.id} sessionId={sessionId} cardKey={cardKey} />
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
  )
}
