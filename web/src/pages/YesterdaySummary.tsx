import { Link } from 'react-router-dom'
import type { Project, YesterdayCard, YesterdaySummary as YesterdaySummaryData } from '../api/types'
import { useWithProject } from '../app/project'
import { agentInfo } from '../ui/agents'
import { AgentSwatch } from '../ui/AgentSwatch'
import { Credits, Money } from '../ui/Money'
import type { CurrencyPref } from '../ui/currency'
import { ProjectTag } from '../ui/ProjectTag'
import { formatTokens } from '../ui/Tokens'

const panel: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 14, padding: 18, borderRadius: 12,
  background: 'var(--surface)', border: '1px solid var(--border)',
}
const subCard: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 10, padding: 14, borderRadius: 10,
  background: '#0F1116', border: '1px solid #1E222C', minWidth: 0,
}
const pill: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 6, padding: '2px 8px', borderRadius: 999,
  background: 'var(--bg)', border: '1px solid var(--border)', fontSize: 11.5, color: 'var(--text-2)',
}
const listScroll: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 280, overflowY: 'auto', paddingRight: 4,
}

const COLUMN_LABEL: Record<string, string> = {
  concluido: 'Concluído',
  revisao: 'Revisão',
  em_andamento: 'Em andamento',
  pausado: 'Pausado',
}

function formatDay(isoDate: string): string {
  if (!isoDate) return ''
  const d = new Date(`${isoDate}T12:00:00`)
  if (Number.isNaN(d.getTime())) return isoDate
  return d.toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' })
}

function CardRow({ c, projects, cur, showWhere }: { c: YesterdayCard; projects: Project[]; cur: CurrencyPref; showWhere: boolean }) {
  const withP = useWithProject()
  const project = projects.find((p) => p.id === c.project_id) ?? null
  const colColor = c.column === 'concluido' ? 'var(--ok)' : c.column === 'revisao' ? 'var(--review)' : c.column === 'em_andamento' ? 'var(--claude)' : 'var(--warn)'
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6, padding: '10px 12px', borderRadius: 8, background: 'var(--surface)', border: '1px solid var(--border)' }}>
      <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
        <Link to={withP(`/cards/${c.key}`)} style={{ display: 'inline-flex', alignItems: 'baseline', gap: 6, textDecoration: 'none', color: 'var(--text)', minWidth: 0 }}>
          <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)', flexShrink: 0 }}>{c.key}</span>
          <span style={{ fontSize: 13.5, fontWeight: 500, overflowWrap: 'anywhere' }}>{c.title}</span>
        </Link>
        <span style={{ ...pill, color: colColor, borderColor: 'var(--border)', flexShrink: 0 }}>
          {COLUMN_LABEL[c.column] ?? c.column}
        </span>
      </div>

      {showWhere && c.where_stopped && (
        <div style={{ fontSize: 12.5, color: '#C3C8D2', lineHeight: 1.4, padding: '6px 8px', borderRadius: 6, background: '#0F1116', border: '1px solid #1C2029' }}>
          {c.where_stopped}
        </div>
      )}

      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '4px 10px', fontSize: 12, color: 'var(--text-2)' }}>
        {project && <ProjectTag project={project} projects={projects} />}
        {(c.tasks_total ?? 0) > 0 && (
          <span>{c.tasks_done ?? 0}/{c.tasks_total} tarefas</span>
        )}
        {(c.todos_open ?? 0) > 0 && (
          <span>{c.todos_open} {c.todos_open === 1 ? 'pendência' : 'pendências'}</span>
        )}
        {(c.cost_usd > 0 || (c.credits ?? 0) > 0 || c.unpriced) && (
          <span>
            <Money usd={c.cost_usd} unpriced={c.unpriced && c.cost_usd === 0} {...cur} />
            <Credits credits={c.credits} />
          </span>
        )}
      </div>
    </div>
  )
}

export function YesterdaySummary({
  yesterday, projects, cur,
}: {
  yesterday?: YesterdaySummaryData; projects: Project[]; cur: CurrencyPref
}) {
  if (!yesterday) return null
  const { implemented, to_continue, by_model } = yesterday
  const maxCost = Math.max(...by_model.map((m) => m.cost_usd), 0)
  const dayLabel = formatDay(yesterday.date)

  return (
    <section aria-labelledby="ontem-t" style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <h2 id="ontem-t" style={{ fontSize: 15.5, fontWeight: 600 }}>Resumo do dia anterior</h2>
          {dayLabel && <span style={pill}>{dayLabel}</span>}
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', fontSize: 13, color: 'var(--text-2)' }}>
          <span>
            Custo do dia:{' '}
            <strong style={{ color: 'var(--text)', fontWeight: 600 }}>
              <Money usd={yesterday.cost_usd} unpriced={yesterday.cost_unpriced && yesterday.cost_usd === 0} {...cur} />
              <Credits credits={yesterday.credits} />
            </strong>
          </span>
        </div>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(270px, 1fr))', gap: 14, alignItems: 'start' }}>
        <div style={subCard}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
              <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--ok)' }} />
              <h3 style={{ fontSize: 13.5, fontWeight: 600 }}>O que foi implementado</h3>
            </div>
            <span style={pill}>{implemented.length}</span>
          </div>
          {implemented.length === 0 ? (
            <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhum card concluído ou em revisão ontem.</p>
          ) : (
            <div className="scroll-list" style={listScroll}>
              {implemented.map((c) => <CardRow key={c.key} c={c} projects={projects} cur={cur} showWhere={false} />)}
            </div>
          )}
        </div>

        <div style={subCard}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
              <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--warn)' }} />
              <h3 style={{ fontSize: 13.5, fontWeight: 600 }}>Continuar implementando</h3>
            </div>
            <span style={pill}>{to_continue.length}</span>
          </div>
          {to_continue.length === 0 ? (
            <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhum card pendente de ontem.</p>
          ) : (
            <div className="scroll-list" style={listScroll}>
              {to_continue.map((c) => <CardRow key={c.key} c={c} projects={projects} cur={cur} showWhere />)}
            </div>
          )}
        </div>

        <div style={subCard}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
              <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--claude)' }} />
              <h3 style={{ fontSize: 13.5, fontWeight: 600 }}>Custo do dia por modelo</h3>
            </div>
            <span style={pill}>{by_model.length}</span>
          </div>
          {by_model.length === 0 ? (
            <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhum uso registrado ontem.</p>
          ) : (
            <div className="scroll-list" style={{ ...listScroll, gap: 10 }}>
              {by_model.map((m) => {
                const tokens = m.input + m.output + m.cache_write + m.cache_read
                const pctWidth = maxCost > 0 ? Math.max(4, Math.round((m.cost_usd / maxCost) * 100)) : 0
                const color = m.agent ? agentInfo(m.agent).color : 'var(--claude)'
                return (
                  <div key={`${m.agent}-${m.model}`} style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                    <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, fontSize: 13 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                        {m.agent && <AgentSwatch agent={m.agent} />}
                        <span className="mono" style={{ fontSize: 12, color: 'var(--text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={m.model}>
                          {m.model || 'desconhecido'}
                        </span>
                      </div>
                      <strong style={{ fontWeight: 600, flexShrink: 0 }}>
                        <Money usd={m.cost_usd} unpriced={m.unpriced && m.cost_usd === 0} {...cur} />
                        <Credits credits={m.credits} />
                      </strong>
                    </div>
                    {pctWidth > 0 && (
                      <div aria-hidden="true" style={{ height: 5, borderRadius: 3, background: 'var(--border)', overflow: 'hidden' }}>
                        <div style={{ height: '100%', width: `${pctWidth}%`, background: color, borderRadius: 3 }} />
                      </div>
                    )}
                    <div style={{ fontSize: 11.5, color: 'var(--text-2)' }}>
                      {formatTokens(tokens)} tokens ({formatTokens(m.input)} ent · {formatTokens(m.output)} saí)
                      {m.unpriced && m.cost_usd > 0 ? ' · + sem preço' : ''}
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
