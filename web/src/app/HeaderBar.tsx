import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { get, patch, post } from '../api/client'
import { useAccountSwitches, useContextLive, useOverview, useSettings } from '../api/queries'
import type { AccountSwitch, AgentSpend, Alert, InstallReport } from '../api/types'
import { ErrorLine } from '../pages/card/shared'
import { AccountSwitchActions } from '../pages/terminals/AccountSwitchBanner'
import { SessionContext } from '../pages/context/ContextMeter'
import { agentInfo } from '../ui/agents'
import { AgentSwatch } from '../ui/AgentSwatch'
import { Credits, Money } from '../ui/Money'
import { formatMoney, useCurrency, type CurrencyPref } from '../ui/currency'
import { useProjectFilter, useWithProject } from './project'
import { openCapture } from '../pages/knowledge/captureStore'

const btn: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', minHeight: 32, padding: '0 10px', borderRadius: 8,
  border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit',
  fontSize: 12.5, cursor: 'pointer', textDecoration: 'none',
}
const btnPrimary: React.CSSProperties = { ...btn, border: 0, background: '#2A2F3A', color: '#fff' }
const pill: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 6, padding: '2px 8px', borderRadius: 999,
  background: 'var(--bg)', border: '1px solid var(--border)', fontSize: 11.5, color: 'var(--text-2)',
}

// Comandos citados no texto do alerta saem em fonte mono.
function withCommands(text: string) {
  return text.split(/(make [a-z-]+)/).map((part, i) => (/^make [a-z-]+$/.test(part) ? <span key={i} className="mono">{part}</span> : part))
}

const LOST_SESSIONS = 'Sessões abertas enquanto os hooks estavam fora não são registradas; reinicie-as.'

// O relatório lista os eventos de hook que mudaram, mais "skill" e "statusLine".
const hooksChanged = (r: InstallReport) => r.changed.some((c) => c !== 'skill' && c !== 'statusLine')

// planAlertExpired: alerta de limite do plano (ou de conta esgotada com a troca
// desligada) cuja janela já reiniciou no relógio do cliente (o daemon só o
// tira na próxima leitura da overview).
export const planAlertExpired = (a: Alert, now: number) =>
  (a.kind === 'plan_limit' || a.kind === 'account_switch_off') && !!a.resets_at && new Date(a.resets_at).getTime() <= now

// O alerta account_switch_off é só texto: "Configuração › Contas" vira link
// para a seção Contas (/config#contas).
const CONFIG_LINK = 'Configuração › Contas'
function withConfigLink(text: string, to: string, onNavigate: () => void) {
  const i = text.lastIndexOf(CONFIG_LINK)
  if (i < 0) return text
  return <>{text.slice(0, i)}<Link to={to} onClick={onNavigate}>{CONFIG_LINK}</Link>{text.slice(i + CONFIG_LINK.length)}</>
}

function IntegrationActions({ alert, onInstalled, onNavigate }: { alert: Alert; onInstalled: (r: InstallReport) => void; onNavigate: () => void }) {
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
        {info.action === 'config' && <Link to={withP('/config')} style={btn} onClick={onNavigate}>Ver Configuração</Link>}
        {canIgnore && (
          <button type="button" style={btn} disabled={busy} onClick={() => ignore.mutate()}>Ignorar</button>
        )}
      </div>
      {plan && (
        <div style={{ flexBasis: '100%', display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
          <span style={{ fontSize: 12.5 }}>{plan.changed.length === 0 ? 'Nada a alterar.' : `Vai alterar: ${plan.changed.join(', ')}. O resto do arquivo não muda.`}</span>
          <button type="button" style={btnPrimary} disabled={busy} onClick={() => install.mutate()}>Confirmar</button>
          <button type="button" style={btn} onClick={() => setPlan(null)}>Cancelar</button>
        </div>
      )}
      <div style={{ flexBasis: '100%' }}><ErrorLine error={preview.error ?? install.error ?? statusline.error ?? rtk.error ?? ignore.error} /></div>
    </>
  )
}

// O alerta account_switch só traz o card: a troca dele sai da lista de trocas,
// entre as que geram alerta (pendente, segurada, recusada), a mais recente.
// Uma troca mais nova de outra sessão, já concluída, não a esconde. Ao seguir
// para o terminal novo (Reabrir, Tentar de novo do sistema), o popover fecha.
function SwitchAlertActions({ cardKey, onNavigate }: { cardKey: string; onNavigate: () => void }) {
  const q = useAccountSwitches()
  const list = Array.isArray(q.data) ? q.data : []
  const s = list
    .filter((x) => x.card_key === cardKey && (x.state === 'pending' || x.state === 'held' || x.state === 'refused'))
    .reduce<AccountSwitch | undefined>((a, x) => (!a || Date.parse(x.created_at) >= Date.parse(a.created_at) ? x : a), undefined)
  return s ? <AccountSwitchActions s={s} btnStyle={btn} onNavigate={onNavigate} /> : null
}

function AlertRow({
  alert, onPause, pausing, onInstalled, onNavigate,
}: {
  alert: Alert; onPause: (key: string) => void; pausing: boolean; onInstalled: (r: InstallReport) => void; onNavigate: () => void
}) {
  const withP = useWithProject()
  const red = alert.kind === 'incomplete'
  return (
    <div
      style={{
        display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '8px 12px', padding: '10px 12px', borderRadius: 10,
        background: red ? '#1F1416' : '#1E1A12', border: `1px solid ${red ? '#4D2427' : '#4A3B17'}`,
      }}
    >
      <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke={red ? 'var(--err)' : 'var(--warn)'} strokeWidth="2" aria-hidden="true" style={{ flexShrink: 0 }}>
        <path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" />
      </svg>
      <div style={{ flex: '1 1 240px', minWidth: 0, fontSize: 13 }}>
        <strong style={{ fontWeight: 500 }}>
          {alert.kind === 'integration'
            ? withCommands(alert.text)
            : alert.kind === 'account_switch_off' ? withConfigLink(alert.text, `${withP('/config')}#contas`, onNavigate) : alert.text}
        </strong>
      </div>
      {alert.kind === 'integration' && alert.integration && <IntegrationActions alert={alert} onInstalled={onInstalled} onNavigate={onNavigate} />}
      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {alert.kind === 'account_switch' && alert.card_key && <SwitchAlertActions cardKey={alert.card_key} onNavigate={onNavigate} />}
        {alert.kind === 'stale' && alert.card_key && (
          <button type="button" style={btn} disabled={pausing} onClick={() => onPause(alert.card_key)}>Mover para Pausado</button>
        )}
        {alert.kind === 'plan_limit' && <Link to={withP('/#plano-limites')} style={btn} onClick={onNavigate}>Ver limites do plano</Link>}
        {alert.kind === 'limit_warn' && <Link to={withP('/config#limites')} style={btn} onClick={onNavigate}>Ajustar limite</Link>}
        {alert.kind === 'unpriced' && <Link to={withP('/config#precos')} style={btn} onClick={onNavigate}>Configurar preços</Link>}
        {alert.card_key && <Link to={withP(`/cards/${alert.card_key}`)} style={btnPrimary} onClick={onNavigate}>Abrir card</Link>}
      </div>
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

export function HeaderBar() {
  const withP = useWithProject()
  const { companyId, projectId } = useProjectFilter()
  const { data } = useOverview(null, false, companyId)
  const liveContexts = useContextLive().data ?? []
  const settings = useSettings().data
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [costPinned, setCostPinned] = useState(false)
  const [costHover, setCostHover] = useState(false)
  const [ctxPinned, setCtxPinned] = useState(false)
  const [ctxHover, setCtxHover] = useState(false)
  const [expandedCtx, setExpandedCtx] = useState<string | null>(null)
  const [installed, setInstalled] = useState<InstallReport | null>(null)
  const [error, setError] = useState('')
  const [now, setNow] = useState(() => Date.now())
  const alertsRef = useRef<HTMLDivElement>(null)
  const costRef = useRef<HTMLDivElement>(null)
  const ctxRef = useRef<HTMLDivElement>(null)
  const costOpen = costPinned || costHover
  const ctxOpen = ctxPinned || ctxHover

  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30000)
    return () => clearInterval(t)
  }, [])

  useEffect(() => {
    if (!open && !costOpen && !ctxOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        setCostPinned(false)
        setCostHover(false)
        setCtxPinned(false)
        setCtxHover(false)
      }
    }
    const onClick = (e: MouseEvent) => {
      const target = e.target as Node
      if (open && alertsRef.current && !alertsRef.current.contains(target)) setOpen(false)
      if (costPinned && costRef.current && !costRef.current.contains(target)) setCostPinned(false)
      if (ctxPinned && ctxRef.current && !ctxRef.current.contains(target)) setCtxPinned(false)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onClick)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onClick)
    }
  }, [open, costOpen, costPinned, ctxOpen, ctxPinned])

  const pause = useMutation({
    mutationFn: (key: string) => patch(`/api/cards/${key}`, { column: 'pausado' }),
    onSuccess: () => { setError(''); qc.invalidateQueries({ queryKey: ['overview'] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e: Error) => setError(e.message),
  })

  const alerts = (data?.alerts ?? []).filter((a) => !planAlertExpired(a, now))
  const today = data?.today
  const activeAgents = today?.active_agents ?? 0
  const hasAttention = alerts.length > 0 || installed !== null || error !== ''
  const hasError = error !== '' || alerts.some((a) => a.kind === 'incomplete')
  const cur: CurrencyPref = { currency: settings?.currency, rate: settings?.brl_rate }
  const dailyPct = today && today.daily_limit_usd > 0 ? Math.round((today.cost_usd / today.daily_limit_usd) * 100) : undefined
  const costWarn = today ? (dailyPct != null && dailyPct >= 80) || today.per_agent.some((l) => l.daily_usd > 0 && l.spent_usd > 0 && l.pct >= l.warn_pct) : false
  const costErr = dailyPct != null && dailyPct >= 100
  const maxCtxPct = liveContexts.length > 0 ? Math.max(...liveContexts.map((c) => Math.round(c.pct))) : null
  const ctxErr = liveContexts.some((c) => c.over80)
  const ctxWarn = !ctxErr && liveContexts.some((c) => c.rewrite || c.idle_over_ttl || c.pct >= 60)

  return (
    <header className="topbar" aria-label="Barra superior">
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
        {data && (
          <span className={activeAgents > 0 ? 'badge badge-live' : 'badge'}>
            <svg width="7" height="7" viewBox="0 0 8 8" aria-hidden="true">
              <circle cx="4" cy="4" r="3.5" fill={activeAgents > 0 ? 'var(--ok)' : 'var(--text-2)'} />
            </svg>
            {activeAgents > 0
              ? `${activeAgents} ${activeAgents === 1 ? 'agente ativo' : 'agentes ativos'}`
              : 'Em espera'}
          </span>
        )}
      </div>

      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
        <div
          ref={ctxRef}
          style={{ position: 'relative', display: 'flex', alignItems: 'center' }}
          onMouseEnter={() => setCtxHover(true)}
          onMouseLeave={() => setCtxHover(false)}
        >
          <button
            type="button"
            className={`topbar-alerts-btn${ctxErr ? ' is-err' : ctxWarn ? ' is-warn' : ''}`}
            aria-label="Contexto das sessões"
            aria-expanded={ctxOpen}
            aria-controls="header-context-panel"
            onClick={() => {
              setOpen(false)
              setCostPinned(false)
              setCostHover(false)
              setCtxPinned((p) => !p)
            }}
          >
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke={ctxErr ? 'var(--err)' : ctxWarn ? 'var(--warn)' : 'var(--review)'} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M12 2 2 7l10 5 10-5-10-5z" />
              <path d="M2 12l10 5 10-5" />
              <path d="M2 17l10 5 10-5" />
            </svg>
            <span style={{ color: liveContexts.length > 0 ? 'var(--text)' : 'var(--text-2)', fontWeight: 500 }}>
              Contexto
            </span>
            {liveContexts.length > 0 && (
              <span style={{ ...pill, padding: '1px 7px', color: ctxErr ? 'var(--err)' : ctxWarn ? 'var(--warn)' : 'var(--text-2)' }}>
                {liveContexts.length}{maxCtxPct != null ? ` · ${maxCtxPct}%` : ''}
              </span>
            )}
          </button>

          {ctxOpen && (
            <section
              id="header-context-panel"
              aria-labelledby="header-context-title"
              className="topbar-popover"
              style={{ width: 'min(520px, calc(100vw - 48px))', gap: 12 }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <h2 id="header-context-title" style={{ fontSize: 14.5, fontWeight: 600 }}>Contexto das sessões vivas</h2>
                  {liveContexts.length > 0 && <span style={pill}>{liveContexts.length}</span>}
                </div>
                {ctxPinned && (
                  <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px', fontSize: 12 }} onClick={() => { setCtxPinned(false); setCtxHover(false) }}>Fechar</button>
                )}
              </div>
              {liveContexts.length === 0 ? (
                <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhuma sessão viva com contexto monitorado.</p>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  {liveContexts.map((l) => (
                    <article
                      key={l.id}
                      aria-label={`Contexto ${l.card_key || l.id}`}
                      style={{
                        display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 10,
                        background: '#0F1116', border: `1px solid ${l.over80 ? '#4D2427' : '#1E222C'}`,
                      }}
                    >
                      <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
                        {l.card_key ? (
                          <Link
                            to={withP(`/cards/${l.card_key}`)}
                            onClick={() => { setCtxPinned(false); setCtxHover(false) }}
                            style={{ color: 'var(--text)', textDecoration: 'none', fontSize: 13.5 }}
                          >
                            <span className="mono" style={{ color: 'var(--text-2)' }}>{l.card_key}</span> <span style={{ fontWeight: 500 }}>{l.card_title}</span>
                          </Link>
                        ) : <span style={{ fontSize: 13, color: 'var(--text-2)' }}>sem card</span>}
                        <button
                          type="button"
                          style={{ ...btn, minHeight: 28, padding: '0 8px', fontSize: 12 }}
                          aria-expanded={expandedCtx === l.id}
                          onClick={() => setExpandedCtx(expandedCtx === l.id ? null : l.id)}
                        >
                          {expandedCtx === l.id ? 'Ocultar detalhes' : 'Ver detalhes'}
                        </button>
                      </div>
                      <SessionContext id={l.id} summary={l} expanded={expandedCtx === l.id} />
                    </article>
                  ))}
                </div>
              )}
            </section>
          )}
        </div>

        {today && (
          <div
            ref={costRef}
            style={{ position: 'relative', display: 'flex', alignItems: 'center' }}
            onMouseEnter={() => setCostHover(true)}
            onMouseLeave={() => setCostHover(false)}
          >
            <button
              type="button"
              className={`topbar-alerts-btn${costErr ? ' is-err' : costWarn ? ' is-warn' : ''}`}
              aria-label="Custo hoje × limite diário"
              aria-expanded={costOpen}
              aria-controls="header-cost-panel"
              onClick={() => {
                setOpen(false)
                setCtxPinned(false)
                setCtxHover(false)
                setCostPinned((p) => !p)
              }}
            >
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke={costErr ? 'var(--err)' : costWarn ? 'var(--warn)' : 'var(--claude)'} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <circle cx="12" cy="12" r="9" />
                <path d="M14.5 9.5a2.5 2.5 0 0 0-5 0c0 2.5 5 1.5 5 4a2.5 2.5 0 0 1-5 0" />
                <path d="M12 6.5v11" />
              </svg>
              <span style={{ color: 'var(--text)', fontWeight: 500 }}>
                <Money usd={today.cost_usd} unpriced={today.cost_unpriced && today.cost_usd === 0} {...cur} />
                <Credits credits={today.credits} />
              </span>
              {dailyPct != null && (
                <span style={{ ...pill, padding: '1px 7px', color: costErr ? 'var(--err)' : costWarn ? 'var(--warn)' : 'var(--text-2)' }}>
                  {dailyPct}%
                </span>
              )}
            </button>

            {costOpen && (
              <section
                id="header-cost-panel"
                aria-labelledby="header-cost-title"
                className="topbar-popover"
                style={{ width: 'min(420px, calc(100vw - 48px))', gap: 14 }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8, flexWrap: 'wrap' }}>
                  <h2 id="header-cost-title" style={{ fontSize: 14.5, fontWeight: 600 }}>Custo hoje × limite diário</h2>
                  <div style={{ display: 'flex', gap: 12, fontSize: 12.5 }}>
                    <Link to={withP('/config#limites')} onClick={() => { setCostPinned(false); setCostHover(false) }}>Limites</Link>
                    <Link to={withP('/analytics')} onClick={() => { setCostPinned(false); setCostHover(false) }}>Analytics</Link>
                  </div>
                </div>
                {today.per_agent.length === 0 ? (
                  <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhum uso nem limite configurado hoje.</p>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                    {today.per_agent.map((l) => <AgentLimit key={l.agent} l={l} cur={cur} />)}
                  </div>
                )}
                <p style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>
                  Marcador cinza = aviso do limite de cada agente.
                  {today.per_agent.filter((l) => l.daily_usd > 0 && l.action).map((l) => ` ${agentInfo(l.agent).name}: ${actionText(l.action)}.`).join('')}
                </p>
              </section>
            )}
          </div>
        )}

        <button
          type="button"
          className="topbar-alerts-btn"
          title="Capturar no Second Brain (Ctrl/Cmd + Shift + K)"
          onClick={() => openCapture({ tab: 'drop', projectId })}
        >
          <span>⬆ Capturar</span>
        </button>

        <div ref={alertsRef} style={{ position: 'relative', display: 'flex', alignItems: 'center', gap: 8 }}>
          <button
            type="button"
            className={`topbar-alerts-btn${hasAttention ? (hasError ? ' is-err' : ' is-warn') : ''}`}
            aria-expanded={open}
            aria-controls="header-alerts-panel"
            onClick={() => {
              setCostPinned(false)
              setCostHover(false)
              setCtxPinned(false)
              setCtxHover(false)
              setOpen((o) => !o)
            }}
          >
          {hasAttention ? (
            <>
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke={hasError ? 'var(--err)' : 'var(--warn)'} strokeWidth="2.2" aria-hidden="true">
                <path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" />
              </svg>
              <span>Precisa de atenção</span>
              {alerts.length > 0 && (
                <span
                  style={{
                    ...pill,
                    padding: '1px 7px',
                    color: hasError ? 'var(--err)' : 'var(--warn)',
                    borderColor: hasError ? '#4D2427' : '#4A3B17',
                  }}
                >
                  {alerts.length}
                </span>
              )}
            </>
          ) : (
            <>
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="var(--ok)" strokeWidth="2.2" aria-hidden="true">
                <path d="M20 6 9 17l-5-5" />
              </svg>
              <span>Sem avisos</span>
            </>
          )}
        </button>

        {open && (
          <section
            id="header-alerts-panel"
            aria-labelledby="header-alerts-title"
            className="topbar-popover"
          >
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <h2 id="header-alerts-title" style={{ fontSize: 14.5, fontWeight: 600 }}>Precisa de atenção</h2>
                {alerts.length > 0 && <span style={{ ...pill, color: 'var(--warn)', borderColor: '#4A3B17' }}>{alerts.length}</span>}
              </div>
              <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px', fontSize: 12 }} onClick={() => setOpen(false)}>Fechar</button>
            </div>

            {error && <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>{error}</p>}

            {installed && (
              <div role="status" style={{ display: 'flex', flexDirection: 'column', gap: 6, padding: 12, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)', fontSize: 13 }}>
                {installed.messages.map((m) => <div key={m}>{m}</div>)}
                {hooksChanged(installed) && <div>{LOST_SESSIONS}</div>}
                <div><button type="button" style={btn} onClick={() => setInstalled(null)}>Entendi</button></div>
              </div>
            )}

            {alerts.length === 0 && !installed && !error ? (
              <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nada precisa de atenção agora.</p>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {alerts.map((a, i) => (
                  <AlertRow
                    key={`${a.kind}-${a.card_key}-${a.agent}-${i}`}
                    alert={a}
                    onPause={(k) => pause.mutate(k)}
                    pausing={pause.isPending}
                    onInstalled={setInstalled}
                    onNavigate={() => setOpen(false)}
                  />
                ))}
              </div>
            )}
          </section>
        )}
        </div>
      </div>
    </header>
  )
}
