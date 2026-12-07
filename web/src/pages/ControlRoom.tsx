import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ErrorLine } from './card/shared'
import { useOverview, useProjects, useSettings } from '../api/queries'
import { forCard, isLive, useTerminals, type TerminalInfo } from '../api/terminals'
import { terminalOfSession } from './terminals/sessionMatch'
import { get, patch, post } from '../api/client'
import type { ActiveSession, AgentSpend, Alert, Card, DomainEvent, InstallReport, Project, SessionWithUsage, Total } from '../api/types'
import { useProjectFilter, useWithProject } from '../app/project'
import { ProjectTag } from '../ui/ProjectTag'
import { agentInfo } from '../ui/agents'
import { AgentSwatch } from '../ui/AgentSwatch'
import { Credits, Money } from '../ui/Money'
import { formatMoney, useCurrency, type CurrencyPref } from '../ui/currency'
import { Tokens, formatTokens } from '../ui/Tokens'
import { WorktreeTag } from '../ui/WorktreeTag'
import { minutesSince } from './boardModel'
import { NewTask } from './NewTask'
import { PlanLimits } from './PlanLimits'
import { ControlRoomContext } from './context/ContextSessions'

const panel: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 12, padding: 18, borderRadius: 12,
  background: 'var(--surface)', border: '1px solid var(--border)',
}
const btn: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', minHeight: 36, padding: '0 12px', borderRadius: 8,
  border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit',
  fontSize: 13, cursor: 'pointer', textDecoration: 'none',
}
const btnPrimary: React.CSSProperties = { ...btn, border: 0, background: '#2A2F3A', color: '#fff' }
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

// Comandos citados no texto do alerta saem em fonte mono.
function withCommands(text: string) {
  return text.split(/(make [a-z-]+)/).map((part, i) => (/^make [a-z-]+$/.test(part) ? <span key={i} className="mono">{part}</span> : part))
}

const LOST_SESSIONS = 'Sessões abertas enquanto os hooks estavam fora não são registradas; reinicie-as.'

// O relatório lista os eventos de hook que mudaram, mais "skill" e "statusLine".
const hooksChanged = (r: InstallReport) => r.changed.some((c) => c !== 'skill' && c !== 'statusLine')

// Ações de um alerta de integração. Reinstalar mostra antes o que vai mudar.
function IntegrationActions({ alert, onInstalled }: { alert: Alert; onInstalled: (r: InstallReport) => void }) {
  const qc = useQueryClient()
  const withP = useWithProject()
  const info = alert.integration!
  const [plan, setPlan] = useState<InstallReport | null>(null)
  const refresh = () => Promise.all([qc.invalidateQueries({ queryKey: ['overview'] }), qc.invalidateQueries({ queryKey: ['agents'] }), qc.invalidateQueries({ queryKey: ['config-log'] })])
  const preview = useMutation({ mutationFn: () => get<InstallReport>('/api/agents/claude/install/plan'), onSuccess: setPlan })
  const install = useMutation({
    mutationFn: () => post<InstallReport>('/api/agents/claude/install'),
    onSuccess: async (r) => { setPlan(null); onInstalled(r); await refresh() },
  })
  const statusline = useMutation({ mutationFn: () => post('/api/agents/claude/statusline', { action: 'install' }), onSuccess: refresh })
  const rtk = useMutation({ mutationFn: () => post('/api/rtk', { action: 'activate' }), onSuccess: refresh })
  const ignore = useMutation({ mutationFn: () => post(`/api/integration/${encodeURIComponent(info.key)}/ignore`), onSuccess: refresh })
  const busy = preview.isPending || install.isPending || statusline.isPending || rtk.isPending || ignore.isPending
  const canIgnore = info.action !== 'restart' && info.action !== 'make_install'
  return (
    <>
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        {info.action === 'reinstall' && !plan && (
          <button type="button" style={btnPrimary} disabled={busy} onClick={() => preview.mutate()}>Reinstalar</button>
        )}
        {info.action === 'statusline' && (
          <>
            <button type="button" style={btnPrimary} disabled={busy} onClick={() => statusline.mutate()}>Restaurar a do Cockpit</button>
            <button type="button" style={btn} disabled={busy} onClick={() => ignore.mutate()}>Manter a atual</button>
          </>
        )}
        {info.action === 'rtk' && (
          <button type="button" style={btnPrimary} disabled={busy} onClick={() => rtk.mutate()}>Reativar</button>
        )}
        {info.action === 'config' && <Link to={withP('/config')} style={btn}>Ver Configuração</Link>}
        {canIgnore && (
          <button type="button" style={btn} disabled={busy} onClick={() => ignore.mutate()}>Ignorar</button>
        )}
      </div>
      {plan && (
        <div style={{ flexBasis: '100%', display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
          <span style={{ fontSize: 13 }}>{plan.changed.length === 0 ? 'Nada a alterar.' : `Vai alterar: ${plan.changed.join(', ')}. O resto do arquivo não muda.`}</span>
          <button type="button" style={btnPrimary} disabled={busy} onClick={() => install.mutate()}>Confirmar</button>
          <button type="button" style={btn} onClick={() => setPlan(null)}>Cancelar</button>
        </div>
      )}
      <div style={{ flexBasis: '100%' }}><ErrorLine error={preview.error ?? install.error ?? statusline.error ?? rtk.error ?? ignore.error} /></div>
    </>
  )
}

function AlertRow({ alert, onPause, pausing, onInstalled }: { alert: Alert; onPause: (key: string) => void; pausing: boolean; onInstalled: (r: InstallReport) => void }) {
  const withP = useWithProject()
  const red = alert.kind === 'incomplete'
  return (
    <div
      style={{
        display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '10px 14px', padding: '12px 14px', borderRadius: 10,
        background: red ? '#1F1416' : '#1E1A12', border: `1px solid ${red ? '#4D2427' : '#4A3B17'}`,
      }}
    >
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke={red ? 'var(--err)' : 'var(--warn)'} strokeWidth="2" aria-hidden="true"><path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" /></svg>
      <div style={{ flex: '1 1 300px', minWidth: 0, fontSize: 13.5 }}><strong style={{ fontWeight: 500 }}>{alert.kind === 'integration' ? withCommands(alert.text) : alert.text}</strong></div>
      {alert.kind === 'integration' && alert.integration && <IntegrationActions alert={alert} onInstalled={onInstalled} />}
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        {alert.kind === 'stale' && alert.card_key && (
          <button type="button" style={btn} disabled={pausing} onClick={() => onPause(alert.card_key)}>Mover para Pausado</button>
        )}
        {alert.kind === 'plan_limit' && <a href="#plano-limites" style={btn}>Ver limites do plano</a>}
        {alert.kind === 'limit_warn' && <Link to={withP('/config#limites')} style={btn}>Ajustar limite</Link>}
        {alert.kind === 'unpriced' && <Link to={withP('/config#precos')} style={btn}>Configurar preços</Link>}
        {alert.card_key && <Link to={withP(`/cards/${alert.card_key}`)} style={btnPrimary}>Abrir card</Link>}
      </div>
    </div>
  )
}

function ActiveCard({ s, terminalId, projects }: { s: ActiveSession; terminalId?: string; projects: Project[] }) {
  const withP = useWithProject()
  const mins = minutesSince(s.started_at)
  const project = projects.find((p) => p.id === (s.effective_project_id ?? s.project_id)) ?? null
  return (
    <article style={{ ...panel, gap: 10, padding: 16 }}>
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

function NoCardRow({ s, projects }: { s: SessionWithUsage; projects: Project[] }) {
  const withP = useWithProject()
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [title, setTitle] = useState('')
  const [error, setError] = useState('')
  // Card já criado nesta tentativa: se o vínculo falhar, o retry só refaz o attach.
  const [createdKey, setCreatedKey] = useState('')
  const create = useMutation({
    mutationFn: async () => {
      let key = createdKey
      if (!key) {
        if (!s.project_id) throw new Error('Esta sessão não pertence a um projeto cadastrado.')
        const card = await post<Card>('/api/cards', { title: title.trim(), project_id: s.project_id })
        key = card.key
        setCreatedKey(key)
        qc.invalidateQueries({ queryKey: ['cards'] })
      }
      await post(`/api/cards/${key}/attach`, { session_id: s.id })
    },
    onSuccess: () => {
      setOpen(false); setTitle(''); setError(''); setCreatedKey('')
      qc.invalidateQueries({ queryKey: ['overview'] }); qc.invalidateQueries({ queryKey: ['cards'] })
    },
    onError: (e: Error) => setError(e.message),
  })
  const inputId = `titulo-${s.id}`
  const dir = s.cwd.split('/').filter(Boolean).slice(-2).join('/')
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 8, background: '#0F1116', border: '1px solid #1C2029' }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <span style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, fontSize: 13 }}>
          <AgentSwatch agent={s.agent} /> ·{' '}
          {s.worktree ? <WorktreeTag path={s.worktree} linked={s.worktree_linked} /> : <span className="mono">{dir || s.cwd}</span>} ·{' '}
          {s.ended_at ? (
            <span style={{ color: 'var(--text-2)' }}>encerrada</span>
          ) : s.pid_dead_at ? (
            <span style={{ color: 'var(--text-2)' }}>processo encerrado</span>
          ) : (
            `${minutesSince(s.started_at)} min`
          )}{' '}
          ·{' '}
          <Money usd={s.usage.cost_usd} unpriced={s.usage.unpriced} /><Credits credits={s.usage.credits} />
        </span>
        {!open && (
          <button type="button" style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }} onClick={() => setOpen(true)}>Criar card desta sessão</button>
        )}
      </div>
      <ProjectTag project={projects.find((p) => p.id === (s.effective_project_id ?? s.project_id)) ?? null} projects={projects} />
      {open && (
        <form
          onSubmit={(e) => { e.preventDefault(); if (createdKey || title.trim()) create.mutate() }}
          style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'flex-end' }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4, flex: '1 1 200px' }}>
            <label htmlFor={inputId} style={{ fontSize: 12, color: 'var(--text-2)' }}>Título do card</label>
            <input
              id={inputId}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              style={{ minHeight: 36, padding: '0 10px', borderRadius: 8, border: '1px solid #2E333E', background: 'var(--surface)', color: 'var(--text)', font: 'inherit' }}
            />
          </div>
          <button type="submit" style={btnPrimary} disabled={create.isPending || (!createdKey && !title.trim())}>{createdKey ? 'Vincular ao card criado' : 'Criar e vincular'}</button>
          <button type="button" style={btn} onClick={() => { setOpen(false); setError('') }}>Cancelar</button>
        </form>
      )}
      {error && (
        <span role="alert" style={{ color: 'var(--err)', fontSize: 13 }}>
          {createdKey && <>O card <Link to={withP(`/cards/${createdKey}`)}>{createdKey}</Link> foi criado, mas não foi vinculado à sessão. </>}
          {error}
          {createdKey && ' Clique em “Vincular ao card criado” para tentar de novo.'}
        </span>
      )}
    </div>
  )
}

// actionText descreve o que acontece em 100% do limite diário do agente.
const actionText = (action: AgentSpend['action']) =>
  action === 'pause' ? 'em 100% o agente é bloqueado (a partir da próxima etapa)' : 'em 100% só avisa'

function AgentLimit({ l, cur }: { l: AgentSpend; cur: CurrencyPref }) {
  const limited = l.daily_usd > 0
  const warn = limited && l.spent_usd > 0 && l.pct >= l.warn_pct
  // Uso misto: parte com preço (somada) e parte sem preço (fora da soma).
  const mixed = l.unpriced && l.spent_usd > 0
  const pref = useCurrency(cur)
  const money = (v: number) => formatMoney(v, pref)
  const tip = limited
    ? `${agentInfo(l.agent).name}: ${money(l.spent_usd)}${mixed ? ' + sem preço' : ''} de ${money(l.daily_usd)} (${l.pct}%${warn ? ', acima do aviso' : ''})`
    : `${agentInfo(l.agent).name}: sem limite diário`
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }} title={tip}>
      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, gap: 8 }}>
        <AgentSwatch agent={l.agent} />
        <span>
          <strong style={{ fontWeight: 600 }}><Money usd={l.spent_usd} unpriced={l.unpriced && l.spent_usd === 0} {...cur} /></strong>
          {mixed && <span style={{ color: 'var(--warn)' }}> + sem preço</span>}
          <Credits credits={l.credits} />{' '}
          <span style={{ color: 'var(--text-2)' }}>
            / {limited ? <Money usd={l.daily_usd} {...cur} /> : 'sem limite'}
            {limited && ` · ${l.pct}%${warn ? ' · aviso' : ''}`}
          </span>
        </span>
      </div>
      <div role="img" aria-label={tip} style={{ position: 'relative', height: 8, borderRadius: 4, background: 'var(--border)' }}>
        <div style={{ position: 'absolute', left: 0, top: 0, bottom: 0, borderRadius: 4, width: `${Math.min(l.pct, 100)}%`, background: agentInfo(l.agent).color, boxShadow: warn ? '0 0 0 2px #FAB219' : undefined }} />
        {limited && <div data-testid={`warn-marker-${l.agent}`} aria-hidden="true" style={{ position: 'absolute', left: `${l.warn_pct}%`, top: -3, width: 2, height: 14, background: '#6B7280' }} />}
      </div>
    </div>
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

// planAlertExpired: alerta de limite do plano cuja janela já reiniciou no
// relógio do cliente (o daemon só o tira na próxima leitura da overview).
const planAlertExpired = (a: Alert, now: number) =>
  a.kind === 'plan_limit' && !!a.resets_at && new Date(a.resets_at).getTime() <= now

export function ControlRoom() {
  const withP = useWithProject()
  const { companyId } = useProjectFilter()
  const { data, isPending, isError } = useOverview(null, false, companyId)
  // Reavalia a validade dos alertas do plano a cada 30 s, sem novo pedido.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30000)
    return () => clearInterval(t)
  }, [])
  // O relatório da reinstalação fica aqui: o alerta some assim que o problema é corrigido.
  const [installed, setInstalled] = useState<InstallReport | null>(null)
  const [eventsOpen, setEventsOpen] = useState(false)
  const settings = useSettings().data
  const terminals = useTerminals().data
  const projects = useProjects().data ?? []
  const qc = useQueryClient()
  const [error, setError] = useState('')
  const pause = useMutation({
    mutationFn: (key: string) => patch(`/api/cards/${key}`, { column: 'pausado' }),
    onSuccess: () => { setError(''); qc.invalidateQueries({ queryKey: ['overview'] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e: Error) => setError(e.message),
  })

  if (isError) return <p role="alert" style={{ color: 'var(--err)' }}>Não foi possível carregar o Overview.</p>
  if (isPending || !data) return <p className="placeholder">Carregando…</p>

  const { today, active, no_card, events } = data
  const alerts = data.alerts.filter((a) => !planAlertExpired(a, now))
  // Só sessões vivas (processo existindo) contam como ativas.
  const alive = active.filter((a) => !a.pid_dead_at)
  const agentsActive = [...new Set(alive.map((a) => agentInfo(a.agent).name))].join(', ')
  const cardsActive = new Set(alive.filter((a) => a.card).map((a) => a.card!.key)).size
  const sessionAgent = new Map<string, string>([...active, ...no_card].map((s) => [s.id, s.agent]))
  const sessionCard = new Map<string, string>(active.filter((a) => a.card).map((a) => [a.id, a.card!.key]))
  const sessionPids = new Set(active.map((a) => a.pid).filter(Boolean))
  const cur = { currency: settings?.currency, rate: settings?.brl_rate }
  const dateText = new Date().toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' })
  const dailyPct = today.daily_limit_usd > 0 ? Math.round((today.cost_usd / today.daily_limit_usd) * 100) : undefined
  const hasAttention = alerts.length > 0 || installed !== null || error !== ''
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
          sub={today.cards_without_live_session > 0 ? `${today.cards_without_live_session} sem sessão viva` : 'todos com sessão viva'}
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

      {hasAttention ? (
        <section aria-labelledby="alertas-t" style={{ ...panel, gap: 10, padding: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <h2 id="alertas-t" style={h2}>Precisa de atenção</h2>
            {alerts.length > 0 && <span style={{ ...pill, color: 'var(--warn)', borderColor: '#4A3B17' }}>{alerts.length}</span>}
          </div>
          {error && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>{error}</p>}
          {installed && (
            <div role="status" style={{ ...panel, background: 'var(--bg)', gap: 6, fontSize: 13 }}>
              {installed.messages.map((m) => <div key={m}>{m}</div>)}
              {hooksChanged(installed) && <div>{LOST_SESSIONS}</div>}
              <div><button type="button" style={btn} onClick={() => setInstalled(null)}>Entendi</button></div>
            </div>
          )}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {alerts.map((a, i) => (
              <AlertRow key={`${a.kind}-${a.card_key}-${a.agent}-${i}`} alert={a} onPause={(k) => pause.mutate(k)} pausing={pause.isPending} onInstalled={setInstalled} />
            ))}
          </div>
        </section>
      ) : (
        <section
          aria-labelledby="alertas-t"
          style={{
            display: 'flex', alignItems: 'center', gap: 10, padding: '10px 14px', borderRadius: 10,
            background: 'var(--surface)', border: '1px solid var(--border)', fontSize: 13, color: 'var(--text-2)',
          }}
        >
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="var(--ok)" strokeWidth="2.2" aria-hidden="true"><path d="M20 6 9 17l-5-5" /></svg>
          <span id="alertas-t" style={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' }}>Precisa de atenção</span>
          <span>Nada precisa de atenção agora.</span>
        </section>
      )}

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 20, alignItems: 'flex-start' }}>
        <div style={{ flex: '3 1 560px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 18 }}>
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
              active.map((s) => <ActiveCard key={s.id} s={s} projects={projects} terminalId={s.pid_dead_at ? undefined : terminalFor(s, terminals, sessionPids)} />)
            )}
          </section>

          <ControlRoomContext />

          {no_card.length > 0 && (
            <section aria-labelledby="avulsa-t" style={panel}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <h2 id="avulsa-t" style={h2}>Sessões sem card</h2>
                  <span style={pill}>{no_card.length}</span>
                </div>
                <span style={{ fontSize: 12, color: 'var(--text-2)' }}>contam no custo do dia</span>
              </div>
              {no_card.map((s) => <NoCardRow key={s.id} s={s} projects={projects} />)}
            </section>
          )}
        </div>

        <div style={{ flex: '2 1 340px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 18 }}>
          <PlanLimits />

          <section aria-labelledby="limite-t" style={{ ...panel, gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8, flexWrap: 'wrap' }}>
              <h2 id="limite-t" style={h2}>Custo hoje × limite diário</h2>
              <div style={{ display: 'flex', gap: 12, fontSize: 12.5 }}>
                <Link to={withP('/config#limites')}>Limites</Link>
                <Link to={withP('/analytics')}>Analytics</Link>
              </div>
            </div>
            {today.per_agent.length === 0 ? (
              <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhum uso nem limite configurado hoje.</p>
            ) : (
              today.per_agent.map((l) => <AgentLimit key={l.agent} l={l} cur={cur} />)
            )}
            <p style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>
              Marcador cinza = aviso do limite de cada agente.
              {today.per_agent.filter((l) => l.daily_usd > 0 && l.action).map((l) => ` ${agentInfo(l.agent).name}: ${actionText(l.action)}.`).join('')}
            </p>
          </section>
        </div>
      </div>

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
