import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useOverview, useProjects, useSettings } from '../api/queries'
import { forCard, isLive, useTerminals, type TerminalInfo } from '../api/terminals'
import { terminalOfSession } from './terminals/sessionMatch'
import type { ActiveSession, DomainEvent, Project, TodayTotals, Total } from '../api/types'
import { useProjectFilter, useWithProject } from '../app/project'
import { ProjectTag } from '../ui/ProjectTag'
import { agentInfo } from '../ui/agents'
import { AgentSwatch } from '../ui/AgentSwatch'
import { Credits, Money } from '../ui/Money'
import { Tokens, formatTokens } from '../ui/Tokens'
import { WorktreeTag } from '../ui/WorktreeTag'
import { minutesSince } from './boardModel'
import { NewTask } from './NewTask'
import { PlanLimits } from './PlanLimits'
import { YesterdaySummary } from './YesterdaySummary'
import { isOnboardingDismissed, markOnboardingDone } from './config/OnboardingWizard'

const panel: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 12, padding: 18, borderRadius: 12,
  background: 'var(--surface)', border: '1px solid var(--border)',
}
const btn: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', minHeight: 36, padding: '0 12px', borderRadius: 8,
  border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit',
  fontSize: 13, cursor: 'pointer', textDecoration: 'none',
}
const h2: React.CSSProperties = { fontSize: 15, fontWeight: 600 }
const pill: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 6, padding: '2px 8px', borderRadius: 999,
  background: 'var(--bg)', border: '1px solid var(--border)', fontSize: 12, color: 'var(--text-2)',
}

const totalTokens = (t: Total) => t.input + t.output + t.cache_write + t.cache_read

function Metric({
  label, value, sub, subColor, progressPct, accent,
}: {
  label: string; value: React.ReactNode; sub: React.ReactNode; subColor?: string; progressPct?: number; accent?: string
}) {
  return (
    <div style={{ ...panel, gap: 6, padding: '16px 18px', position: 'relative', overflow: 'hidden' }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <span style={{ fontSize: 11.5, fontWeight: 600, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>{label}</span>
        {accent && <span aria-hidden="true" style={{ width: 7, height: 7, borderRadius: '50%', background: accent }} />}
      </div>
      <span style={{ fontSize: 28, fontWeight: 600, letterSpacing: '-0.025em', lineHeight: 1.15 }}>{value}</span>
      {progressPct != null && (
        <div aria-hidden="true" style={{ height: 4, borderRadius: 2, background: 'var(--border)', overflow: 'hidden', marginTop: 2 }}>
          <div style={{ height: '100%', width: `${Math.min(progressPct, 100)}%`, background: progressPct >= 90 ? 'var(--err)' : progressPct >= 80 ? 'var(--warn)' : 'var(--claude)' }} />
        </div>
      )}
      <span style={{ fontSize: 12.5, color: subColor ?? 'var(--text-2)' }}>{sub}</span>
    </div>
  )
}

function ActiveCard({ s, terminalId, projects, cols }: { s: ActiveSession; terminalId?: string; projects: Project[]; cols: number }) {
  const withP = useWithProject()
  const mins = minutesSince(s.started_at)
  const project = projects.find((p) => p.id === (s.effective_project_id ?? s.project_id)) ?? null
  const flex = cols <= 1 ? '1 1 100%' : `0 0 calc((100% - ${(cols - 1) * 12}px) / ${cols})`
  return (
    <article style={{ ...panel, gap: 10, padding: 16, flex, minWidth: cols <= 1 ? 0 : 260, maxWidth: '100%' }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <strong><AgentSwatch agent={s.agent} /></strong>
          {s.model && <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{s.model}</span>}
          {s.pid_dead_at ? (
            <span className="badge" style={{ color: 'var(--warn)' }}>
              <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" aria-hidden="true"><path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" /></svg>
              processo encerrado há {minutesSince(s.pid_dead_at)} min
            </span>
          ) : (
            <span className="badge badge-live">
              <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="3.5" fill="var(--ok)" /></svg>
              Ao vivo · {mins} min
            </span>
          )}
        </div>
        {terminalId && (
          <Link to={withP(`/terminals?id=${encodeURIComponent(terminalId)}`)} style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }}>Ver terminal</Link>
        )}
      </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '6px 12px' }}>
        <ProjectTag project={project} projects={projects} />
        <WorktreeTag path={s.worktree} linked={s.worktree_linked} branch={s.branch} />
      </div>

      {s.card ? (
        <Link to={withP(`/cards/${s.card.key}`)} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', gap: 8, textDecoration: 'none', color: 'var(--text)' }}>
          <span className="mono" style={{ fontSize: 12.5, color: 'var(--text-2)' }}>{s.card.key}</span>
          <span style={{ fontSize: 15, fontWeight: 500 }}>{s.card.title}</span>
        </Link>
      ) : (
        <span style={{ fontSize: 13, color: 'var(--text-2)' }}>sem card</span>
      )}

      {s.last_activity && (
        <div className="mono" style={{ padding: '8px 10px', borderRadius: 8, background: '#0F1116', fontSize: 12, color: '#C3C8D2', border: '1px solid #1C2029' }}>{s.last_activity}</div>
      )}

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px 18px', fontSize: 12.5, color: 'var(--text-2)', paddingTop: 4, borderTop: '1px solid var(--border)' }}>
        <span>Sessão <strong style={{ color: 'var(--text)', fontWeight: 500 }}><Tokens n={totalTokens(s.session_usage)} /></strong> tokens</span>
        <span>Custo <strong style={{ color: 'var(--text)', fontWeight: 500 }}><Money usd={s.session_usage.cost_usd} unpriced={s.session_usage.unpriced} /><Credits credits={s.session_usage.credits} /></strong></span>
        {s.card && <span>Card <strong style={{ color: 'var(--text)', fontWeight: 500 }}><Money usd={s.card_totals.cost_usd} unpriced={s.card_totals.unpriced} /><Credits credits={s.card_totals.credits} /></strong></span>}
        {s.readiness && <span>Handoff <strong style={{ color: 'var(--text)', fontWeight: 500 }}>{s.readiness.met} de {s.readiness.total} itens</strong></span>}
      </div>
    </article>
  )
}

const pad = (n: number) => String(n).padStart(2, '0')
function eventText(e: DomainEvent): string {
  const d = (e.data ?? {}) as { path?: string; command?: string; text?: string }
  return d.path ?? d.command ?? d.text ?? ''
}

// terminalFor: o terminal vivo da sessão (mesmo pid: o PTY roda o próprio
// agente); sem pid igual, um terminal vivo do card que não seja de outra sessão.
function terminalFor(s: ActiveSession, terminals: TerminalInfo[] | undefined, sessionPids: Set<number>): string | undefined {
  const live = (terminals ?? []).filter(isLive)
  const own = terminalOfSession(s, live)
  if (own) return own.id
  if (!s.card) return undefined
  return forCard(live, s.card.key).find((t) => !sessionPids.has(t.pid))?.id
}

// inProgressSummary: dos cards em andamento, os parados sem sessão viva e os manuais.
function inProgressSummary({ cards_in_progress, cards_without_live_session: dead, cards_manual: manual }: TodayTotals): string {
  if (cards_in_progress === 0) return 'nenhum'
  const parts = []
  if (dead > 0) parts.push(`${dead} sem sessão viva`)
  if (manual > 0) parts.push(`${manual} ${manual === 1 ? 'manual' : 'manuais'}`)
  return parts.join(' · ') || 'todos com sessão viva'
}

export function ControlRoom() {
  const withP = useWithProject()
  const { companyId } = useProjectFilter()
  const { data, isPending, isError } = useOverview(null, false, companyId)
  const [eventsOpen, setEventsOpen] = useState(false)
  const [onboardingDismissed, setOnboardingDismissed] = useState(() => isOnboardingDismissed())
  const settings = useSettings().data
  const terminals = useTerminals().data
  const projectsQ = useProjects()
  const projects = projectsQ.data ?? []

  if (isError) return <p role="alert" style={{ color: 'var(--err)' }}>Não foi possível carregar o Overview.</p>
  if (isPending || !data) return <p className="placeholder">Carregando…</p>

  const { today, active, no_card, events } = data
  // Só sessões vivas (processo existindo) contam como ativas.
  const alive = active.filter((a) => !a.pid_dead_at)
  const agentsActive = [...new Set(alive.map((a) => agentInfo(a.agent).name))].join(', ')
  const cardsActive = new Set(alive.filter((a) => a.card).map((a) => a.card!.key)).size
  const sessionAgent = new Map<string, string>([...active, ...(no_card ?? [])].map((s) => [s.id, s.agent]))
  const sessionCard = new Map<string, string>(active.filter((a) => a.card).map((a) => [a.id, a.card!.key]))
  const sessionPids = new Set(active.map((a) => a.pid).filter(Boolean))
  const cur = { currency: settings?.currency, rate: settings?.brl_rate }
  const dateText = new Date().toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' })
  const dailyPct = today.daily_limit_usd > 0 ? Math.round((today.cost_usd / today.daily_limit_usd) * 100) : undefined
  const latestEv = events[0]

  return (
    <div style={{ maxWidth: 1220, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 20 }}>
      <header style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-end', justifyContent: 'space-between', gap: 16 }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <h1 style={{ fontSize: 26, fontWeight: 600, letterSpacing: '-0.02em' }}>Overview</h1>
            <span className={today.active_agents > 0 ? 'badge badge-live' : 'badge'}>
              <svg width="7" height="7" viewBox="0 0 8 8" aria-hidden="true">
                <circle cx="4" cy="4" r="3.5" fill={today.active_agents > 0 ? 'var(--ok)' : 'var(--text-2)'} />
              </svg>
              {today.active_agents > 0 ? 'Ao vivo' : 'Em espera'}
            </span>
          </div>
          <p style={{ margin: 0, color: 'var(--text-2)', fontSize: 13.5 }}>
            {dateText} · {today.active_agents} {today.active_agents === 1 ? 'agente ativo' : 'agentes ativos'} em {cardsActive} {cardsActive === 1 ? 'card' : 'cards'}
          </p>
        </div>
        <NewTask />
      </header>

      {projectsQ.isSuccess && projects.length === 0 && !settings?.demo && !onboardingDismissed && (
        <section
          aria-label="Primeiros passos"
          style={{ ...panel, flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 14, borderColor: 'rgba(79, 140, 255, 0.4)' }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4, flex: '1 1 320px' }}>
            <strong style={{ fontSize: 15 }}>Configure a plataforma em 3 passos</strong>
            <span style={{ fontSize: 13.5, color: 'var(--text-2)' }}>
              Conecte seus agentes instalados, escolha as pastas dos seus projetos e organize espaços e contas sem complicação.
            </span>
          </div>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <Link to="/config#inicio" style={{ ...btn, background: 'var(--text)', color: 'var(--bg)', borderColor: 'var(--text)', fontWeight: 500 }}>
              Começar configuração guiada
            </Link>
            <button
              type="button"
              style={btn}
              onClick={() => {
                markOnboardingDone()
                setOnboardingDismissed(true)
              }}
            >
              Dispensar
            </button>
          </div>
        </section>
      )}

      <section aria-label="Resumo de hoje" style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(210px, 1fr))', gap: 12 }}>
        <Metric
          label="Agentes ativos"
          value={today.active_agents}
          sub={agentsActive || 'nenhum agente rodando'}
          accent={today.active_agents > 0 ? 'var(--ok)' : undefined}
        />
        <Metric
          label="Cards em andamento"
          value={today.cards_in_progress}
          sub={inProgressSummary(today)}
          subColor={today.cards_without_live_session > 0 ? 'var(--warn)' : undefined}
          accent={today.cards_without_live_session > 0 ? 'var(--warn)' : undefined}
        />
        <Metric
          label="Custo hoje"
          value={<><Money usd={today.cost_usd} unpriced={today.cost_unpriced && today.cost_usd === 0} {...cur} /><Credits credits={today.credits} /></>}
          sub={<>de <Money usd={today.daily_limit_usd} {...cur} /> somando os limites diários{today.cost_unpriced ? ' · há uso sem preço' : ''}</>}
          progressPct={dailyPct}
        />
        <Metric
          label="Tokens hoje"
          value={formatTokens(today.tokens_input + today.tokens_output + today.tokens_cache_write + today.tokens_cache_read)}
          sub={`${formatTokens(today.tokens_input)} entrada · ${formatTokens(today.tokens_output)} saída · ${formatTokens(today.tokens_cache_write + today.tokens_cache_read)} cache`}
        />
      </section>

      <PlanLimits />

      <YesterdaySummary yesterday={data.yesterday} projects={projects} cur={cur} />

      <section aria-labelledby="ativos-t" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <h2 id="ativos-t" style={h2}>Agentes rodando agora</h2>
            {active.length > 0 && <span style={pill}>{active.length}</span>}
          </div>
          <Link to={withP('/terminals')} style={{ fontSize: 13 }}>Abrir terminais</Link>
        </div>
        {active.length === 0 ? (
          <div style={{ ...panel, padding: '18px 20px', color: 'var(--text-2)', fontSize: 13.5 }}>
            Nenhum agente rodando agora.
          </div>
        ) : (
          <div
            data-testid="active-agents-row"
            className="scroll-list"
            style={{ display: 'flex', flexDirection: 'row', gap: 12, overflowX: 'auto', paddingBottom: 6, alignItems: 'stretch' }}
          >
            {active.map((s) => (
              <ActiveCard
                key={s.id}
                s={s}
                projects={projects}
                cols={Math.min(active.length, 4)}
                terminalId={s.pid_dead_at ? undefined : terminalFor(s, terminals, sessionPids)}
              />
            ))}
          </div>
        )}
      </section>

      <section aria-labelledby="feed-t" style={{ ...panel, padding: '14px 18px', gap: 12 }}>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flex: '1 1 280px' }}>
            <h2 id="feed-t" style={h2}>Eventos dos hooks</h2>
            <span style={pill}>{events.length}</span>
            {!eventsOpen && latestEv && (
              <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {pad(new Date(latestEv.at).getHours())}:{pad(new Date(latestEv.at).getMinutes())} · {latestEv.kind}
                {eventText(latestEv) ? ` · ${eventText(latestEv)}` : ''}
              </span>
            )}
          </div>
          <button
            type="button"
            style={{ ...btn, minHeight: 32, fontSize: 12.5 }}
            aria-expanded={eventsOpen}
            onClick={() => setEventsOpen((o) => !o)}
          >
            {eventsOpen ? 'Ocultar eventos' : 'Mostrar eventos'}
          </button>
        </div>
        {eventsOpen && (
          events.length === 0 ? (
            <span style={{ fontSize: 13, color: 'var(--text-2)' }}>Nenhum evento ainda.</span>
          ) : (
            <ol className="scroll-list" style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 10, maxHeight: 320, overflowY: 'auto' }}>
              {events.map((e) => {
                const at = new Date(e.at)
                const ag = sessionAgent.get(e.session_id)
                const ck = sessionCard.get(e.session_id)
                return (
                  <li key={e.id} style={{ display: 'grid', gridTemplateColumns: '46px 1fr', gap: 10, fontSize: 13 }}>
                    <span className="mono" style={{ color: 'var(--text-2)' }}>{pad(at.getHours())}:{pad(at.getMinutes())}</span>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
                      <span style={{ display: 'flex', alignItems: 'center', gap: 6, color: 'var(--text-2)' }}>
                        {ag && <AgentSwatch agent={ag} />}{ag && ' · '}{ck && `${ck} · `}{e.kind}
                      </span>
                      <span className="mono" style={{ fontSize: 12.5, overflowWrap: 'anywhere' }}>{eventText(e)}</span>
                    </div>
                  </li>
                )
              })}
            </ol>
          )
        )}
      </section>
    </div>
  )
}
