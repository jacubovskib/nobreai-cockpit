import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post } from '../api/client'
import { useCompanies, usePlanLimits, useSettings } from '../api/queries'
import type { AccountPlanLimits, PlanPoint, PlanWindowState, ProviderPlanLimits } from '../api/types'
import { useProjectFilter } from '../app/project'
import { agentInfo } from '../ui/agents'
import { AgentSwatch } from '../ui/AgentSwatch'
import { btn, panel } from './card/shared'
import { SWITCH_OFF_TEXT } from './config/SpacesAndProjects'

const h2 = { fontSize: 16, fontWeight: 600, letterSpacing: '-0.01em' } as const
const providerCard: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 12, padding: '14px 16px', borderRadius: 10,
  background: '#0F1116', border: '1px solid #1E222C', minWidth: 0,
}
const pill: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 6, padding: '2px 8px', borderRadius: 999,
  background: 'var(--bg)', border: '1px solid var(--border)', fontSize: 11.5, color: 'var(--text-2)',
}
const WEEKDAYS = ['dom', 'seg', 'ter', 'qua', 'qui', 'sex', 'sáb']
const pad = (n: number) => String(n).padStart(2, '0')

const clock = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`

// duration: "2 h 14 min", "45 min", "1 d 3 h". Menos de 1 min = "menos de 1 min".
export function duration(ms: number): string {
  const min = Math.floor(ms / 60000)
  if (min < 1) return 'menos de 1 min'
  if (min < 60) return `${min} min`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h} h ${min % 60} min`
  return `${Math.floor(h / 24)} d ${h % 24} h`
}

// resetText: "reinicia em 2 h 14 min (às 17:30)"; semanal: "reinicia em 2 d 3 h (sáb às 09:00)".
export function resetText(iso: string, now: number, weekday: boolean): string {
  const at = new Date(iso)
  const when = `${weekday ? `${WEEKDAYS[at.getDay()]} ` : ''}às ${clock(at)}`
  return `reinicia em ${duration(at.getTime() - now)} (${when})`
}

const pct = (v: number) => `${Math.round(v)}%`

// Sparkline em SVG puro. Eixo X: as últimas `hours` h; eixo Y: 0–100%.
export function Sparkline({ points, now, hours, label, color = 'var(--claude)' }: { points: PlanPoint[]; now: number; hours: number; label: string; color?: string }) {
  if (points.length === 0) return <span style={{ fontSize: 12, color: 'var(--text-2)' }}>sem histórico nas últimas {hours} h</span>
  const W = 160, H = 32, span = hours * 3600000
  const x = (t: number) => Math.max(0, Math.min(W, ((t - (now - span)) / span) * W))
  const y = (v: number) => H - 2 - (Math.max(0, Math.min(100, v)) / 100) * (H - 4)
  const vals = points.map((p) => p.used_pct)
  const min = Math.min(...vals), max = Math.max(...vals), last = vals[vals.length - 1]
  const coords = points.map((p) => `${x(new Date(p.at).getTime()).toFixed(1)},${y(p.used_pct).toFixed(1)}`)
  const aria = `${label}, últimas ${hours} h: mínimo ${pct(min)}, máximo ${pct(max)}, último ${pct(last)}`
  return (
    <svg role="img" aria-label={aria} viewBox={`0 0 ${W} ${H}`} width="100%" height={H} preserveAspectRatio="none" style={{ maxWidth: 220, display: 'block' }}>
      <title>{aria}</title>
      {points.length > 1
        ? <polyline points={coords.join(' ')} fill="none" stroke={color} strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
        : <circle cx={coords[0].split(',')[0]} cy={coords[0].split(',')[1]} r="2" fill={color} />}
    </svg>
  )
}

// ActiveFor: a etiqueta da conta que é a ativa agora em uma ou mais empresas.
function ActiveFor({ names }: { names?: string[] }) {
  if (!names || names.length === 0) return null
  return <span className="badge">ativa em {names.join(', ')}</span>
}

function WindowRow({ name, label, w, history, warn, now, weekday, color = 'var(--claude)', testPrefix = '' }: {
  name: string; label: string; w: PlanWindowState | null; history: PlanPoint[]; warn: number; now: number; weekday: boolean; color?: string; testPrefix?: string
}) {
  const sub: React.CSSProperties = { fontSize: 13, color: 'var(--text-2)' }
  // Expirada pelo daemon ou pelo relógio do cliente (resets_at já passou).
  const expired = !!w && (w.expired || (!!w.resets_at && new Date(w.resets_at).getTime() <= now))
  let body: React.ReactNode
  if (!w) {
    body = <span style={sub}>sem dados ainda</span>
  } else if (expired) {
    body = <span style={sub}>reiniciada — aguardando nova leitura</span>
  } else {
    const over = w.used_pct >= warn
    const resetCopy = w.resets_at
      ? resetText(w.resets_at, now, weekday)
      : (w.used_pct === 0 ? 'sem uso na janela' : 'sem horário de reinício')
    body = (
      <>
        <div
          role="meter" aria-label={`${label}: ${pct(w.used_pct)} usado`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(w.used_pct)}
          style={{ position: 'relative', height: 10, borderRadius: 5, background: 'var(--border)' }}
        >
          <div style={{ position: 'absolute', left: 0, top: 0, bottom: 0, borderRadius: 5, width: `${Math.min(w.used_pct, 100)}%`, background: color, boxShadow: over ? '0 0 0 2px #FAB219' : undefined }} />
          <div data-testid={`plan-warn-marker-${testPrefix}${name}`} aria-hidden="true" style={{ position: 'absolute', left: `${warn}%`, top: -3, width: 2, height: 16, background: '#6B7280' }} />
        </div>
        <span style={{ ...sub, fontSize: 12.5 }}>
          {resetCopy} · atualizado há {duration(now - new Date(w.received_at).getTime())}
        </span>
      </>
    )
  }
  const pctColor = w && !expired ? (w.used_pct >= 95 ? 'var(--err)' : w.used_pct >= warn ? 'var(--warn)' : 'var(--text)') : undefined
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 13, gap: 8 }}>
        <span style={{ fontWeight: 500, color: 'var(--text)' }}>{label}</span>
        {w && !expired && (
          <strong style={{ fontSize: 17, fontWeight: 600, fontVariantNumeric: 'tabular-nums', color: pctColor }}>
            {pct(w.used_pct)}{w.used_pct >= warn && <span style={{ fontSize: 12, color: 'var(--warn)', fontWeight: 500 }}> · aviso</span>}
          </strong>
        )}
      </div>
      {body}
      <Sparkline points={history} now={now} hours={24} label={label} color={color} />
    </div>
  )
}

export function PlanLimits() {
  const qc = useQueryClient()
  const { projectId, app, companyId } = useProjectFilter()
  const exact = app === 'geral'
  const { data, isPending, isError } = usePlanLimits(24, projectId, exact, companyId)
  // Troca desligada (limite 0) com alguma empresa de mais de uma conta: a
  // ativa é sempre a primeira, avisado no topo das contas do Claude.
  const settings = useSettings()
  const companies = useCompanies()
  const switchOff = settings.data?.account_switch_pct === 0 &&
    (Array.isArray(companies.data) ? companies.data : []).some((c) => (c.claude_accounts?.length ?? 0) > 1)
  const refresh = useMutation({
    mutationFn: () => post('/api/plan-limits/refresh'),
    onSuccess: () => Promise.all([qc.invalidateQueries({ queryKey: ['plan'] }), qc.invalidateQueries({ queryKey: ['overview'] })]),
  })
  // Reavalia os tempos relativos a cada 30 s, sem novo pedido.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30000)
    return () => clearInterval(t)
  }, [])

  const providers: ProviderPlanLimits[] = data && Array.isArray(data.providers) ? data.providers : []
  // Empresa que não permite Claude nem Antigravity devolve ambos vazios — oculta o painel.
  if (data && Array.isArray(data.accounts) && data.accounts.length === 0 && providers.length === 0) return null

  const accounts: AccountPlanLimits[] = data
    ? Array.isArray(data.accounts)
      ? data.accounts
      : [{ name: data.account ?? '', default: true, five_hour: data.five_hour, seven_day: data.seven_day, history: data.history }]
    : []
  const singleName = accounts.length === 1 ? accounts[0].name : ''
  const anyClaudeData = accounts.some((a) => a.five_hour || a.seven_day)
  const anyProviderData = providers.some((p) => p.five_hour || p.seven_day)
  const anyData = anyClaudeData || anyProviderData
  const showClaudeHeading = providers.length > 0 && accounts.length > 0

  let body: React.ReactNode
  if (isError) body = <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>Não foi possível carregar os limites do plano.</p>
  else if (isPending || !data) body = <p className="placeholder">Carregando…</p>
  else if (!anyData) {
    // Nunca mostra 0%: sem leitura é "sem dados", não "plano zerado".
    body = (
      <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>
        Sem dados do plano ainda{singleName ? ` para a conta ${singleName}` : ''}. Os percentuais chegam pela status line do Claude Code, depois da primeira resposta de uma sessão
        (contas por assinatura; plano sem limites de uso não envia nada), ou pelo Antigravity CLI (<span className="mono">agy usage</span>). Confira a integração em <Link to="/config#agentes">Configuração</Link>.
      </p>
    )
  } else {
    const blocks: React.ReactNode[] = []
    if (accounts.length === 1 && anyClaudeData) {
      const a = accounts[0]
      blocks.push(
        <div key="claude-single" style={providerCard}>
          {showClaudeHeading && (
            <strong style={{ fontSize: 13.5, fontWeight: 600 }}>
              <AgentSwatch agent="claude" />{a.name ? <span style={{ fontWeight: 400, color: 'var(--text-2)' }}> · {a.name}</span> : null}
            </strong>
          )}
          <ActiveFor names={a.active_for} />
          <WindowRow name="five_hour" label="Sessão de 5 h" w={a.five_hour} history={a.history?.five_hour ?? []} warn={data.warn_pct} now={now} weekday={false} />
          <WindowRow name="seven_day" label="Semana" w={a.seven_day} history={a.history?.seven_day ?? []} warn={data.warn_pct} now={now} weekday />
        </div>,
      )
    } else if (accounts.length > 1) {
      accounts.forEach((a, i) => {
        blocks.push(
          <div key={`claude-${a.name || i}`} style={providerCard}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
              <strong style={{ fontSize: 13.5, fontWeight: 600 }}>
                {showClaudeHeading && <><AgentSwatch agent="claude" /> · </>}
                {a.name || 'padrão'}{a.default && a.name ? <span style={{ fontWeight: 400, color: 'var(--text-2)' }}> (padrão)</span> : null}
              </strong>
              <ActiveFor names={a.active_for} />
            </div>
            {!a.five_hour && !a.seven_day ? (
              <span style={{ fontSize: 13, color: 'var(--text-2)' }}>sem dados ainda</span>
            ) : (
              <>
                <WindowRow name="five_hour" label="Sessão de 5 h" w={a.five_hour} history={a.history?.five_hour ?? []} warn={data.warn_pct} now={now} weekday={false} />
                <WindowRow name="seven_day" label="Semana" w={a.seven_day} history={a.history?.seven_day ?? []} warn={data.warn_pct} now={now} weekday />
              </>
            )}
          </div>,
        )
      })
    }
    providers.forEach((p, i) => {
      if (!p.five_hour && !p.seven_day) return
      const info = agentInfo(p.agent)
      const color = p.agent === 'agy' ? 'var(--agy)' : info.color
      const prefix = `${p.agent}-${i}-`
      blocks.push(
        <div key={`prov-${p.agent}-${p.group || i}`} style={providerCard}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
            <strong style={{ fontSize: 13.5, fontWeight: 600 }}>
              <AgentSwatch agent={p.agent} />{p.group ? <span style={{ fontWeight: 400, color: 'var(--text-2)' }}> · {p.group}</span> : null}
            </strong>
          </div>
          <WindowRow name="five_hour" label="Sessão de 5 h" w={p.five_hour} history={p.history?.five_hour ?? []} warn={data.warn_pct} now={now} weekday={false} color={color} testPrefix={prefix} />
          <WindowRow name="seven_day" label="Semana" w={p.seven_day} history={p.history?.seven_day ?? []} warn={data.warn_pct} now={now} weekday color={color} testPrefix={prefix} />
        </div>,
      )
    })
    body = (
      <>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(290px, 1fr))', gap: 14 }}>
          {blocks}
        </div>
        <p style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>Marcador cinza = aviso em {data.warn_pct}%.</p>
      </>
    )
  }

  return (
    <section id="plano-limites" aria-labelledby="plano-t" style={{ ...panel, gap: 14, padding: 20, borderColor: '#2C3344' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <h2 id="plano-t" style={h2}>Limites do plano</h2>
          {singleName && !showClaudeHeading && <span style={pill}>conta {singleName}</span>}
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          {data?.refreshable && (
            <button
              type="button"
              style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }}
              disabled={refresh.isPending}
              onClick={() => refresh.mutate()}
            >
              {refresh.isPending ? 'Atualizando…' : 'Atualizar'}
            </button>
          )}
        </div>
      </div>
      {refresh.isError && <p role="alert" style={{ margin: 0, fontSize: 12, color: 'var(--err)' }}>{(refresh.error as Error).message}</p>}
      {switchOff && accounts.length > 0 && <p style={{ margin: 0, fontSize: 12.5, color: 'var(--warn)' }}>{SWITCH_OFF_TEXT}</p>}
      {body}
    </section>
  )
}
