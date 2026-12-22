import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { get, post } from '../../api/client'
import { customTitle, isLive, type TerminalInfo } from '../../api/terminals'
import type { Company, Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { hexToRgba, spaceColor } from '../../app/spaceColor'
import { agentInfo } from '../../ui/agents'
import { AgentIcon } from '../../ui/AgentIcon'
import { LazyTerminalView } from '../../ui/LazyTerminalView'
import { Markdown } from '../../ui/Markdown'
import { ProjectTag } from '../../ui/ProjectTag'
import { CtxChip } from './TileContext'
import { AccountPicker } from './AccountPicker'
import { AccountSwitchBanner } from './AccountSwitchBanner'
import { TileInput } from './TileInput'
import { EFFORT_OPTIONS, modelsForAgent, resolveLiveModel, supportsLiveModelSwitch } from './agentModels'
import { isRun } from './panelModel'
import type { TerminalActivity } from './terminalActivity'
import { selectedStyle } from './selection'
import { SpaceBadge, TerminalStateBadge } from './TerminalStateBadge'

export interface ChatToolCall {
  name: string
  summary: string
  input?: string
}

export interface ChatMessage {
  id: string
  role: 'user' | 'assistant' | 'event'
  text: string
  tools?: ChatToolCall[]
  at?: string
}

export interface TerminalChatResponse {
  terminal_id: string
  session_id?: string
  source: 'transcript' | 'events' | 'none'
  agent: string
  model?: string
  messages: ChatMessage[]
}

export interface FocusItem {
  t: TerminalInfo
  project: Project | null
  company?: Company | null
  activity?: TerminalActivity
  cardKey: string
  sessionId: string
  ctxPct: number | null
  whereStopped: string
}

export interface TerminalFocusLayoutProps {
  items: FocusItem[]
  activeId: string | null
  projects: Project[]
  ctxLimit: number
  onSelect: (id: string) => void
  onCreateNew: () => void
  onCreateCheapest: () => void
  onOpenPanel: (id: string) => void
}

type ViewMode = 'chat' | 'terminal'

const segBtn = (on: boolean): React.CSSProperties => ({
  minHeight: 30, padding: '0 11px', borderRadius: 7, font: 'inherit', fontSize: 12.5, cursor: 'pointer',
  background: on ? '#222836' : 'transparent',
  color: on ? '#fff' : 'var(--text-2)',
  border: `1px solid ${on ? '#4E6AA8' : 'var(--border)'}`,
  fontWeight: on ? 600 : 400,
})

const quickKeyBtn: React.CSSProperties = {
  minHeight: 26, padding: '0 9px', borderRadius: 6, font: 'inherit', fontSize: 11.5, cursor: 'pointer',
  background: '#161922', color: 'var(--text-2)', border: '1px solid #2A2F3A',
}

function shortDir(dir: string) {
  const parts = dir.replace(/\/+$/, '').split('/')
  return parts[parts.length - 1] || dir
}

function formatTime(iso?: string) {
  if (!iso) return ''
  const ms = Date.parse(iso)
  if (!Number.isFinite(ms)) return ''
  const d = new Date(ms)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function ChatStream({
  item, live, onSwitchTerminal, onStreamState,
}: {
  item: FocusItem
  live: boolean
  onSwitchTerminal: () => void
  onStreamState?: (connected: boolean) => void
}) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const [keyBusy, setKeyBusy] = useState('')
  const [keyErr, setKeyErr] = useState('')
  const [streamData, setStreamData] = useState<TerminalChatResponse | null>(null)
  const hasES = typeof EventSource !== 'undefined'

  const q = useQuery({
    queryKey: ['terminals', 'messages', item.t.id, item.sessionId],
    queryFn: () => {
      const qs = item.sessionId ? `?session=${encodeURIComponent(item.sessionId)}` : ''
      return get<TerminalChatResponse>(`/api/terminals/${encodeURIComponent(item.t.id)}/messages${qs}`)
    },
    refetchInterval: live && !hasES ? 2000 : false,
  })

  // SSE em tempo real para simular chat contínuo sem polling HTTP.
  useEffect(() => {
    setStreamData(null)
    if (!live || !hasES) {
      onStreamState?.(false)
      return
    }
    const qs = item.sessionId ? `?session=${encodeURIComponent(item.sessionId)}` : ''
    const es = new EventSource(`/api/terminals/${encodeURIComponent(item.t.id)}/messages/stream${qs}`)
    const onMessages = (e: Event) => {
      try {
        const parsed = JSON.parse((e as MessageEvent).data) as TerminalChatResponse
        setStreamData(parsed)
        onStreamState?.(true)
      } catch {
        // ignora frame malformado
      }
    }
    es.addEventListener('messages', onMessages)
    es.onopen = () => onStreamState?.(true)
    es.onerror = () => onStreamState?.(false)
    return () => {
      es.removeEventListener('messages', onMessages)
      es.close()
      onStreamState?.(false)
    }
  }, [item.t.id, item.sessionId, live, hasES, onStreamState])

  const data = streamData ?? q.data
  const messages = data?.messages ?? []
  const source = data?.source ?? 'none'
  const lastId = messages[messages.length - 1]?.id ?? ''

  useEffect(() => {
    const el = scrollRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [item.t.id, messages.length, lastId])

  const sendKey = async (key: 'yes' | 'no' | 'enter' | 'esc' | 'ctrl_c') => {
    setKeyBusy(key)
    setKeyErr('')
    try {
      await post(`/api/terminals/${encodeURIComponent(item.t.id)}/key`, { key })
    } catch (e) {
      setKeyErr(e instanceof Error ? e.message : 'erro ao enviar tecla')
    } finally {
      setKeyBusy('')
    }
  }

  return (
    <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
      <div
        ref={scrollRef}
        className="scroll-list"
        aria-label="Conversa do agente"
        style={{
          flex: 1, minHeight: 0, overflowY: 'auto', overscrollBehavior: 'contain',
          padding: '16px 20px', display: 'flex', flexDirection: 'column', gap: 12,
        }}
      >
        {q.isPending && <p className="placeholder" style={{ margin: 0 }}>Carregando conversa…</p>}
        {q.isError && (
          <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>
            Não foi possível carregar o histórico da conversa.
          </p>
        )}
        {!q.isPending && !q.isError && messages.length === 0 && (
          <div style={{ margin: 'auto', textAlign: 'center', maxWidth: 420, display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'center' }}>
            <p style={{ margin: 0, fontSize: 14, color: 'var(--text-2)' }}>
              Ainda não há mensagens estruturadas para esta sessão. Envie uma mensagem abaixo ou abra o terminal para acompanhar a saída em tempo real.
            </p>
            <button type="button" style={segBtn(false)} onClick={onSwitchTerminal}>
              Ver no Terminal
            </button>
          </div>
        )}
        {source === 'events' && messages.length > 0 && (
          <div style={{ fontSize: 12, color: 'var(--text-2)', padding: '6px 10px', borderRadius: 8, background: '#141720', border: '1px solid var(--border)' }}>
            Mostrando atividade ao vivo da sessão · alterne para <strong>Terminal</strong> para ver a saída completa.
          </div>
        )}
        {messages.map((m) => {
          if (m.role === 'user') {
            return (
              <div
                key={m.id}
                style={{
                  alignSelf: 'flex-end', maxWidth: '82%',
                  padding: '10px 14px', borderRadius: '14px 14px 4px 14px',
                  background: '#1E293B', border: '1px solid #334155',
                  fontSize: 13.5, lineHeight: 1.5, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere',
                }}
              >
                <div>{m.text}</div>
                {m.at && <div style={{ fontSize: 10.5, color: 'var(--text-2)', marginTop: 4, textAlign: 'right' }}>{formatTime(m.at)}</div>}
              </div>
            )
          }
          if (m.role === 'event') {
            return (
              <div
                key={m.id}
                style={{
                  display: 'flex', alignItems: 'baseline', gap: 10, fontSize: 12.5,
                  padding: '6px 10px', borderRadius: 8, background: '#11141B', border: '1px solid #1E222C',
                }}
              >
                {m.at && <span className="mono" style={{ fontSize: 11, color: 'var(--text-2)', flexShrink: 0 }}>{formatTime(m.at)}</span>}
                <span className="mono" style={{ overflowWrap: 'anywhere', color: 'var(--text)' }}>{m.text}</span>
              </div>
            )
          }
          return (
            <div
              key={m.id}
              style={{
                alignSelf: 'flex-start', maxWidth: '92%', width: '100%',
                padding: '12px 15px', borderRadius: '4px 14px 14px 14px',
                background: '#14171F', border: '1px solid var(--border)',
                display: 'flex', flexDirection: 'column', gap: 8,
              }}
            >
              {m.text && <Markdown text={m.text} />}
              {m.tools && m.tools.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                  {m.tools.map((tc, i) => (
                    <details
                      key={`${m.id}-t-${i}`}
                      style={{
                        borderRadius: 6, background: '#0E1016', border: '1px solid #1E2432',
                        padding: '5px 9px', fontSize: 12,
                      }}
                    >
                      <summary style={{ cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 8, color: 'var(--text-2)' }}>
                        <span className="mono" style={{ color: '#93C5FD', fontWeight: 600 }}>{tc.name}</span>
                        {tc.summary && <span className="mono" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{tc.summary}</span>}
                      </summary>
                      {tc.input && (
                        <pre className="mono" style={{ margin: '6px 0 0', fontSize: 11.5, color: 'var(--text-2)', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
                          {tc.input}
                        </pre>
                      )}
                    </details>
                  ))}
                </div>
              )}
              {m.at && <div style={{ fontSize: 10.5, color: 'var(--text-2)' }}>{formatTime(m.at)}</div>}
            </div>
          )
        })}
      </div>

      {live && (
        <div
          style={{
            display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6,
            padding: '6px 14px', borderTop: '1px solid var(--border)', background: '#101218',
          }}
        >
          <span style={{ fontSize: 11.5, color: 'var(--text-2)', marginRight: 4 }}>Atalhos do terminal:</span>
          <button type="button" style={{ ...quickKeyBtn, color: 'var(--ok)', borderColor: '#24502C' }} disabled={!!keyBusy} onClick={() => sendKey('yes')}>Aprovar (y)</button>
          <button type="button" style={{ ...quickKeyBtn, color: 'var(--warn)', borderColor: '#4A3B17' }} disabled={!!keyBusy} onClick={() => sendKey('no')}>Recusar (n)</button>
          <button type="button" style={quickKeyBtn} disabled={!!keyBusy} onClick={() => sendKey('enter')}>Enter</button>
          <button type="button" style={quickKeyBtn} disabled={!!keyBusy} onClick={() => sendKey('esc')}>Esc</button>
          <button type="button" style={{ ...quickKeyBtn, color: 'var(--err)', borderColor: '#4D2427' }} disabled={!!keyBusy} onClick={() => sendKey('ctrl_c')}>Ctrl+C</button>
          {keyErr && <span role="alert" style={{ fontSize: 11.5, color: 'var(--err)', marginLeft: 6 }}>{keyErr}</span>}
        </div>
      )}
    </div>
  )
}

export function TerminalFocusLayout({
  items, activeId, projects, ctxLimit, onSelect, onCreateNew, onCreateCheapest, onOpenPanel,
}: TerminalFocusLayoutProps) {
  const withP = useWithProject()
  const [mode, setMode] = useState<ViewMode>('chat')
  const [sseLive, setSseLive] = useState(false)
  const [switchStatus, setSwitchStatus] = useState('')
  const [switchBusy, setSwitchBusy] = useState(false)
  const cur = items.find((x) => x.t.id === activeId) ?? items[0] ?? null

  useEffect(() => {
    setSwitchStatus('')
  }, [cur?.t.id])

  if (!cur) {
    return (
      <div style={{ padding: 24, borderRadius: 12, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--text-2)', fontSize: 14 }}>
        Nenhum terminal visível nesta aba.
      </div>
    )
  }

  const live = isLive(cur.t)
  const agent = agentInfo(cur.t.agent)
  const title = customTitle(cur.t) || cur.cardKey || agent.name
  const canSwitchLive = live && supportsLiveModelSwitch(cur.t.agent)
  const liveModels = modelsForAgent(cur.t.agent).filter((m) => m.value !== '')

  const sendLiveCommand = async (cmd: string, label: string) => {
    setSwitchBusy(true)
    setSwitchStatus('')
    try {
      await post(`/api/terminals/${encodeURIComponent(cur.t.id)}/input`, { text: cmd })
      setSwitchStatus(label)
    } catch (e) {
      setSwitchStatus(e instanceof Error ? e.message : 'erro ao trocar')
    } finally {
      setSwitchBusy(false)
    }
  }

  return (
    <section
      aria-label="Layout Foco e Chat"
      data-testid="focus-layout"
      style={{
        display: 'grid',
        gridTemplateColumns: '260px minmax(0, 1fr)',
        gap: 12,
        height: 'calc(100vh - 200px)',
        minHeight: 520,
      }}
    >
      {/* Sidebar de sessões/terminais */}
      <aside
        aria-label="Lista de sessões"
        style={{
          display: 'flex', flexDirection: 'column', minHeight: 0,
          borderRadius: 12, border: '1px solid var(--border)', background: 'var(--surface)', overflow: 'hidden',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, padding: '10px 12px', borderBottom: '1px solid var(--border)' }}>
          <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>
            Sessões ({items.length})
          </span>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
            <button
              type="button"
              style={{ ...quickKeyBtn, color: 'var(--ok)', borderColor: '#24502C' }}
              title="Abrir chat no modelo mais barato com esforço baixo"
              onClick={onCreateCheapest}
            >
              + Econômico
            </button>
            <button type="button" style={{ ...quickKeyBtn, color: 'var(--text)' }} onClick={onCreateNew}>+ Novo</button>
          </div>
        </div>
        <div className="scroll-list" style={{ flex: 1, minHeight: 0, overflowY: 'auto', padding: 6, display: 'flex', flexDirection: 'column', gap: 4 }}>
          {items.map((it) => {
            const selected = it.t.id === cur.t.id
            const itLive = isLive(it.t)
            const itTitle = customTitle(it.t) || it.cardKey || agentInfo(it.t.agent).name
            const itAccent = spaceColor(it.company)
            const itAct = it.activity
            const itemBorder = itAct === 'waiting'
              ? 'rgba(245, 158, 11, 0.85)'
              : itAct === 'done' && !selected
                ? 'rgba(34, 197, 94, 0.65)'
                : selected
                  ? (itAccent ?? '#4E6AA8')
                  : itAccent ? hexToRgba(itAccent, 0.28) : 'transparent'
            const itemBg = itAccent
              ? hexToRgba(itAccent, selected ? 0.22 : 0.08)
              : selected ? '#1D2433' : 'transparent'
            return (
              <button
                key={it.t.id}
                type="button"
                aria-current={selected ? 'true' : undefined}
                data-space-color={itAccent ?? undefined}
                data-activity={itAct ?? undefined}
                className={itAct === 'waiting' ? 'term-attention-waiting' : undefined}
                onClick={() => onSelect(it.t.id)}
                style={{
                  display: 'flex', flexDirection: 'column', gap: 5, textAlign: 'left',
                  padding: '9px 10px', borderRadius: 8, cursor: 'pointer', font: 'inherit',
                  background: itemBg,
                  borderTop: `1px solid ${itemBorder}`,
                  borderRight: `1px solid ${itemBorder}`,
                  borderBottom: `1px solid ${itemBorder}`,
                  borderLeft: itAccent ? `3px solid ${itAccent}` : `1px solid ${itemBorder}`,
                  color: 'var(--text)',
                  ...selectedStyle(selected),
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                  <span
                    aria-hidden="true"
                    style={{
                      width: 7, height: 7, borderRadius: '50%', flexShrink: 0,
                      background: itAccent ?? (itLive ? 'var(--ok)' : '#4B5563'),
                    }}
                  />
                  <AgentIcon agent={it.t.agent} size={14} />
                  <span style={{ fontSize: 13, fontWeight: selected ? 600 : 500, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1 }}>
                    {itTitle}
                  </span>
                  {it.ctxPct !== null && <CtxChip pct={it.ctxPct} limit={ctxLimit} />}
                </div>
                <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, fontSize: 11.5, color: 'var(--text-2)', paddingLeft: 14 }}>
                  {it.company && <SpaceBadge company={it.company} compact />}
                  {itAct && itAct !== 'ended' && <TerminalStateBadge state={itAct} compact />}
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {it.project ? it.project.name : shortDir(it.t.dir ?? '')}
                  </span>
                  {it.cardKey && itTitle !== it.cardKey && <span className="mono">· {it.cardKey}</span>}
                </div>
              </button>
            )
          })}
        </div>
      </aside>

      {/* Painel principal: Chat ou Terminal */}
      <div
        style={{
          display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0,
          borderRadius: 12, border: '1px solid var(--border)', background: 'var(--surface)', overflow: 'hidden',
        }}
      >
        <header
          style={{
            display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10,
            padding: '10px 14px', borderBottom: '1px solid var(--border)',
            borderTop: spaceColor(cur.company) ? `3px solid ${spaceColor(cur.company)}` : undefined,
            background: spaceColor(cur.company) ? hexToRgba(spaceColor(cur.company)!, 0.12) : '#12151C',
          }}
        >
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, minWidth: 0 }}>
            <AgentIcon agent={cur.t.agent} size={16} />
            <strong style={{ fontSize: 14.5 }}>{title}</strong>
            {cur.company && <SpaceBadge company={cur.company} />}
            {cur.activity && cur.activity !== 'ended' && <TerminalStateBadge state={cur.activity} />}
            {cur.cardKey && (
              <Link to={withP(`/cards/${cur.cardKey}`)} className="badge mono" style={{ textDecoration: 'none' }}>
                {cur.cardKey}
              </Link>
            )}
            {cur.project && <ProjectTag project={cur.project} projects={projects} />}
            <AccountPicker terminalId={cur.t.id} account={cur.t.account} agent={cur.t.agent} cardKey={cur.cardKey} style={{ fontSize: 11.5 }} />
            <span className="badge" style={{ color: live ? 'var(--ok)' : 'var(--text-2)' }}>
              {live ? (mode === 'chat' && sseLive ? 'SSE ao vivo' : 'ao vivo') : 'encerrado'}
            </span>
            {cur.ctxPct !== null && <CtxChip pct={cur.ctxPct} limit={ctxLimit} />}
            {switchStatus && <span style={{ fontSize: 11.5, color: 'var(--text-2)' }}>{switchStatus}</span>}
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6 }}>
            {canSwitchLive && (
              <>
                <select
                  aria-label="Trocar modelo"
                  value=""
                  disabled={switchBusy}
                  style={{ ...quickKeyBtn, minHeight: 30, color: 'var(--text)', background: '#14171D' }}
                  onChange={(e) => {
                    const resolved = resolveLiveModel(cur.t.agent, e.target.value)
                    if (resolved) sendLiveCommand(`/model ${resolved}`, `Modelo → ${resolved}`)
                  }}
                >
                  <option value="">Modelo…</option>
                  {liveModels.map((m) => <option key={m.value} value={m.value}>{m.label}</option>)}
                </select>
                <select
                  aria-label="Trocar esforço"
                  value=""
                  disabled={switchBusy}
                  style={{ ...quickKeyBtn, minHeight: 30, color: 'var(--text)', background: '#14171D' }}
                  onChange={(e) => {
                    if (e.target.value) sendLiveCommand(`/effort ${e.target.value}`, `Esforço → ${e.target.value}`)
                  }}
                >
                  <option value="">Esforço…</option>
                  {EFFORT_OPTIONS.filter((o) => o.value !== '').map((o) => (
                    <option key={o.value} value={o.value}>{o.label}</option>
                  ))}
                </select>
              </>
            )}
            <div role="group" aria-label="Visualização da sessão" style={{ display: 'inline-flex', gap: 4 }}>
              <button type="button" aria-pressed={mode === 'chat'} style={segBtn(mode === 'chat')} onClick={() => setMode('chat')}>
                Chat
              </button>
              <button type="button" aria-pressed={mode === 'terminal'} style={segBtn(mode === 'terminal')} onClick={() => setMode('terminal')}>
                Terminal
              </button>
            </div>
            <button type="button" style={segBtn(false)} onClick={() => onOpenPanel(cur.t.id)} title="Abrir em tela cheia">
              Expandir
            </button>
          </div>
        </header>

        <AccountSwitchBanner terminalId={cur.t.id} sessionId={cur.sessionId} cardKey={cur.cardKey} />

        {mode === 'chat' ? (
          <ChatStream item={cur} live={live} onSwitchTerminal={() => setMode('terminal')} onStreamState={setSseLive} />
        ) : (
          <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', background: '#0B0D12' }}>
            <LazyTerminalView key={cur.t.id} id={cur.t.id} />
          </div>
        )}

        {live && (
          <TileInput
            terminalId={cur.t.id}
            agent={cur.t.agent}
            agentName={agent.name}
            cardKey={cur.cardKey}
            project={cur.project}
            run={isRun(cur.t)}
            simple={false}
          />
        )}
      </div>
    </section>
  )
}
