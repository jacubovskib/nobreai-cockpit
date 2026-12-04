import { memo, useEffect, useState } from 'react'
import { useOverview, usePlanLimits } from '../../api/queries'
import type { CompanyScope } from '../../app/project'
import { agentInfo } from '../../ui/agents'
import { claudeAccounts, claudeChip, kiroText, providerChip, providerPlans, worstTone, type PlanTone } from './planStripModel'

const COLOR: Record<PlanTone, string> = { ok: 'var(--ok)', warn: 'var(--warn)', crit: 'var(--err)', stale: 'var(--text-2)' }
const sub: React.CSSProperties = { fontSize: 12, color: 'var(--text-2)' }
const card: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 6, minWidth: 220, flex: '1 1 220px', padding: '8px 12px',
  border: '1px solid var(--border)', borderRadius: 8, background: 'var(--surface)',
}

// Faixa do plano sob o cabeçalho dos Terminais: reusa as consultas da Sala de Controle
// e some por inteiro quando não há leitura alguma.
export const PlanStrip = memo(function PlanStrip({
  simple, hasKiro, projectId = null, exact = false, companyId = null,
}: {
  simple: boolean; hasKiro: boolean; projectId?: number | null; exact?: boolean; companyId?: CompanyScope
}) {
  const plan = usePlanLimits(24, projectId, exact, companyId)
  const overview = useOverview(null, false, companyId)
  // Reavalia os tempos relativos a cada 30 s sem redesenhar a página.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30000)
    return () => clearInterval(t)
  }, [])

  const accs = claudeAccounts(plan.data, now, projectId != null)
  const provs = providerPlans(plan.data, now)
  const perAgent = overview.data?.today?.per_agent
  const kiro = kiroText(Array.isArray(perAgent) ? perAgent : undefined, hasKiro)
  if (accs.length === 0 && provs.length === 0 && kiro === null) return null

  if (simple) {
    const chip = (key: string, text: string, tone: PlanTone) => (
      <span key={key} data-tone={tone} style={{ ...sub, color: COLOR[tone], border: `1px solid ${COLOR[tone]}`, borderRadius: 999, padding: '2px 10px' }}>{text}</span>
    )
    // No modo compacto mostra só grupos com uso > 0 (ou o primeiro se todos forem 0%).
    const activeProvs = provs.filter((pr) => pr.windows.some((w) => (w.pct ?? 0) > 0))
    const chipProvs = activeProvs.length > 0 ? activeProvs : provs.slice(0, 1)
    return (
      <section aria-label="Uso do plano" style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        {accs.map((a, i) => chip(`claude-${a.name || i}`, claudeChip(a.windows, a.name), worstTone(a.windows)))}
        {chipProvs.map((pr, i) => chip(`prov-${pr.agent}-${pr.group || i}`, providerChip(pr, agentInfo(pr.agent).name), worstTone(pr.windows)))}
        {kiro !== null && chip('kiro', `Kiro ${kiro}`, 'ok')}
      </section>
    )
  }
  return (
    <section aria-label="Uso do plano" style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
      {accs.map((a, i) => (
        <div key={a.name || `claude-${i}`} style={card}>
          <strong style={{ fontSize: 13, color: agentInfo('claude').color }}>{a.name ? `Claude · ${a.name}` : 'Claude'}</strong>
          {a.windows.length === 0 ? (
            <span style={sub}>sem leitura ainda</span>
          ) : (
            a.windows.map((w) => (
              <div key={w.key} style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, gap: 8 }}>
                  <span>{w.label}</span>
                  <strong style={{ fontWeight: 600, color: COLOR[w.tone] }}>{w.value}</strong>
                </div>
                {w.pct !== null && (
                  <div
                    role="meter"
                    data-tone={w.tone}
                    aria-label={`${accs.length > 1 && a.name ? `${a.name} · ` : ''}${w.label}: ${w.value} usado`}
                    aria-valuemin={0}
                    aria-valuemax={100}
                    aria-valuenow={Math.round(w.pct)}
                    style={{ height: 6, borderRadius: 3, background: 'var(--border)', overflow: 'hidden' }}
                  >
                    <div style={{ height: '100%', width: `${Math.min(w.pct, 100)}%`, background: COLOR[w.tone] }} />
                  </div>
                )}
                {w.reset && <span style={sub}>{w.reset}</span>}
              </div>
            ))
          )}
        </div>
      ))}
      {provs.map((pr, i) => {
        const info = agentInfo(pr.agent)
        const title = pr.group ? `${info.name} · ${pr.group}` : info.name
        return (
          <div key={`prov-${pr.agent}-${pr.group || i}`} style={card}>
            <strong style={{ fontSize: 13, color: info.color }}>{title}</strong>
            {pr.windows.map((w) => (
              <div key={w.key} style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, gap: 8 }}>
                  <span>{w.label}</span>
                  <strong style={{ fontWeight: 600, color: COLOR[w.tone] }}>{w.value}</strong>
                </div>
                {w.pct !== null && (
                  <div
                    role="meter"
                    data-tone={w.tone}
                    aria-label={`${title} · ${w.label}: ${w.value} usado`}
                    aria-valuemin={0}
                    aria-valuemax={100}
                    aria-valuenow={Math.round(w.pct)}
                    style={{ height: 6, borderRadius: 3, background: 'var(--border)', overflow: 'hidden' }}
                  >
                    <div style={{ height: '100%', width: `${Math.min(w.pct, 100)}%`, background: COLOR[w.tone] }} />
                  </div>
                )}
                {w.reset && <span style={sub}>{w.reset}</span>}
              </div>
            ))}
          </div>
        )
      })}
      {kiro !== null && (
        <div style={card}>
          <strong style={{ fontSize: 13, color: agentInfo('kiro').color }}>Kiro</strong>
          <span style={{ fontSize: 13 }}>{kiro}</span>
        </div>
      )}
    </section>
  )
})
