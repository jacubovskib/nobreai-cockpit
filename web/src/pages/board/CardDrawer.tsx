import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { patch } from '../../api/client'
import { useCard } from '../../api/queries'
import type { CardSummary, CardType, Column, Priority, Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { AgentSwatch } from '../../ui/AgentSwatch'
import { Credits, Money } from '../../ui/Money'
import { ProjectTag } from '../../ui/ProjectTag'
import { ReadinessPips } from '../../ui/ReadinessPips'
import { COLUMNS, PRIORITY_COLOR, PRIORITY_LABEL, PRIORITY_ORDER, TYPE_COLOR, TYPE_ICON, TYPE_LABEL, manualLabel } from '../boardModel'

const TYPES = Object.keys(TYPE_LABEL) as CardType[]

const fieldSelect: React.CSSProperties = {
  minHeight: 34, padding: '0 8px', borderRadius: 6, border: '1px solid #2E333E',
  background: '#0F1116', color: 'var(--text)', font: 'inherit', fontSize: 12.5,
}
const btn: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minHeight: 34, padding: '0 12px',
  borderRadius: 8, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)',
  font: 'inherit', fontSize: 13, fontWeight: 500, cursor: 'pointer', textDecoration: 'none',
}
const btnPrimary: React.CSSProperties = { ...btn, border: '1px solid #E8EAEE', background: '#E8EAEE', color: '#0E1014' }
const sectionTitle: React.CSSProperties = {
  fontSize: 11.5, fontWeight: 600, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em', margin: 0,
}

const TASK_STATUS_LABEL: Record<string, string> = {
  a_fazer: 'A fazer',
  em_andamento: 'Andamento',
  em_revisao: 'Revisão',
  concluida: 'Concluída',
}

export function CardDrawer({
  summary, projects, onClose,
}: {
  summary: CardSummary; projects: Project[]; onClose: () => void
}) {
  const withP = useWithProject()
  const qc = useQueryClient()
  const detailQ = useCard(summary.key)
  const detail = detailQ.data
  const c = detail ?? summary
  const [error, setError] = useState('')
  const [pointsDraft, setPointsDraft] = useState(c.points != null ? String(c.points) : '')
  const [assigneeDraft, setAssigneeDraft] = useState(c.assignee ?? '')

  useEffect(() => {
    setPointsDraft(c.points != null ? String(c.points) : '')
    setAssigneeDraft(c.assignee ?? '')
  }, [c.key, c.points, c.assignee])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])

  const update = useMutation({
    mutationFn: (body: Record<string, unknown>) => patch(`/api/cards/${summary.key}`, body),
    onSuccess: () => {
      setError('')
      qc.invalidateQueries({ queryKey: ['cards'] })
      qc.invalidateQueries({ queryKey: ['card', summary.key] })
      qc.invalidateQueries({ queryKey: ['overview'] })
    },
    onError: (e: Error) => setError(e.message),
  })

  const project = projects.find((p) => p.id === c.project_id) ?? null
  const isEpic = c.type === 'epico'
  const cardTo = withP(`/cards/${summary.key}`)
  const totals = detail?.totals ?? summary.totals
  const readiness = detail?.readiness ?? summary.readiness
  const content = detail?.content
  const typeColor = TYPE_COLOR[c.type] ?? 'var(--text-2)'

  const commitPoints = () => {
    const raw = pointsDraft.trim()
    if (raw === '') {
      if (c.points != null) update.mutate({ points: null })
      return
    }
    const n = Number(raw.replace(',', '.'))
    if (!Number.isNaN(n) && n >= 0 && n !== c.points) update.mutate({ points: n })
  }

  const commitAssignee = () => {
    const next = assigneeDraft.trim()
    if (next !== (c.assignee ?? '')) update.mutate({ assignee: next })
  }

  return (
    <div
      className="board-drawer-backdrop"
      role="presentation"
      onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}
    >
      <aside className="board-drawer" aria-label={`Detalhes do card ${summary.key}`}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, padding: '14px 18px', borderBottom: '1px solid var(--border)' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
            <span style={{ color: typeColor, fontSize: 13 }} aria-hidden="true">{TYPE_ICON[c.type] ?? '●'}</span>
            <span className="mono" style={{ fontSize: 13, fontWeight: 600, color: 'var(--text)' }}>{summary.team_key ?? summary.key}</span>
            {project && <ProjectTag project={project} projects={projects} />}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Link to={cardTo} style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }}>Abrir página ↗</Link>
            <button type="button" style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }} onClick={onClose}>Fechar</button>
          </div>
        </div>

        <div className="scroll-list" style={{ flex: 1, minHeight: 0, overflowY: 'auto', padding: '16px 18px', display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <h2 style={{ fontSize: 18, fontWeight: 600, lineHeight: 1.3 }}>{c.title}</h2>
            {summary.parent_key && (
              <Link to={withP(`/cards/${summary.parent_key}`)} style={{ alignSelf: 'flex-start', fontSize: 12, padding: '2px 8px', borderRadius: 6, background: 'rgba(167, 139, 250, 0.14)', border: '1px solid rgba(167, 139, 250, 0.35)', color: '#D8CCFF', textDecoration: 'none' }}>
                ◆ {summary.parent_title || summary.parent_key}
              </Link>
            )}
          </div>

          {error && <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>{error}</p>}

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 10, padding: 12, borderRadius: 10, background: '#111318', border: '1px solid var(--border)' }}>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Status
              <select
                aria-label="Status do card"
                value={c.column}
                disabled={update.isPending}
                onChange={(e) => update.mutate({ column: e.target.value as Column })}
                style={fieldSelect}
              >
                {COLUMNS.map((col) => <option key={col.id} value={col.id}>{col.label}</option>)}
              </select>
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Prioridade
              <select
                aria-label="Prioridade do card"
                value={c.priority || 'media'}
                disabled={update.isPending}
                onChange={(e) => update.mutate({ priority: e.target.value as Priority })}
                style={{ ...fieldSelect, color: PRIORITY_COLOR[c.priority || 'media'] }}
              >
                {PRIORITY_ORDER.map((p) => <option key={p} value={p}>{PRIORITY_LABEL[p]}</option>)}
              </select>
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Tipo
              <select
                aria-label="Tipo do card"
                value={c.type || 'tarefa'}
                disabled={update.isPending}
                onChange={(e) => update.mutate({ type: e.target.value as CardType })}
                style={fieldSelect}
              >
                {TYPES.map((t) => <option key={t} value={t}>{TYPE_LABEL[t]}</option>)}
              </select>
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Pontos
              <input
                aria-label="Pontos do card"
                type="number"
                min={0}
                step="0.5"
                value={pointsDraft}
                disabled={update.isPending}
                onChange={(e) => setPointsDraft(e.target.value)}
                onBlur={commitPoints}
                onKeyDown={(e) => { if (e.key === 'Enter') commitPoints() }}
                placeholder="—"
                style={fieldSelect}
              />
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Pessoa
              <input
                aria-label="Pessoa responsável"
                type="text"
                value={assigneeDraft}
                disabled={update.isPending}
                onChange={(e) => setAssigneeDraft(e.target.value)}
                onBlur={commitAssignee}
                onKeyDown={(e) => { if (e.key === 'Enter') commitAssignee() }}
                placeholder="Sem responsável"
                style={fieldSelect}
              />
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Prazo
              <input
                aria-label="Prazo do card"
                type="date"
                value={c.due_at ?? ''}
                disabled={update.isPending}
                onChange={(e) => update.mutate({ due_at: e.target.value })}
                style={fieldSelect}
              />
            </label>
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px 16px', fontSize: 12.5, color: 'var(--text-2)', padding: '10px 12px', borderRadius: 10, background: '#111318', border: '1px solid var(--border)' }}>
            {c.manual && <span className="badge">{manualLabel(c.assignee)}</span>}
            {summary.agent && <span><AgentSwatch agent={summary.agent} /></span>}
            {c.branch && <span className="mono">{c.branch}</span>}
            <span>Custo <strong style={{ color: 'var(--text)' }}><Money usd={totals.cost_usd} unpriced={totals.unpriced} /><Credits credits={totals.credits} /></strong></span>
            {readiness && readiness.total > 0 && (
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <ReadinessPips met={readiness.met} total={readiness.total} />
                Handoff {readiness.met}/{readiness.total}
              </span>
            )}
          </div>

          {c.where_stopped && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={sectionTitle}>Onde parei</h3>
              <div style={{ padding: '10px 12px', borderRadius: 8, background: '#0F1116', border: '1px solid #232730', fontSize: 13, lineHeight: 1.45, whiteSpace: 'pre-wrap' }}>
                {c.where_stopped}
              </div>
            </div>
          )}

          {c.goal && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={sectionTitle}>Objetivo</h3>
              <p style={{ margin: 0, fontSize: 13, lineHeight: 1.45, color: 'var(--text)' }}>{c.goal}</p>
            </div>
          )}

          {c.done_when && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={sectionTitle}>Critério de pronto</h3>
              <p style={{ margin: 0, fontSize: 13, lineHeight: 1.45, color: 'var(--text-2)' }}>{c.done_when}</p>
            </div>
          )}

          {content?.plan && content.plan.tasks.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={sectionTitle}>Plano ({content.plan.tasks.filter((t) => t.status === 'concluida').length}/{content.plan.tasks.length})</h3>
              <ul style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 6 }}>
                {content.plan.tasks.map((t) => (
                  <li key={t.n} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, fontSize: 13, padding: '6px 10px', borderRadius: 6, background: '#0F1116', border: '1px solid #1E222C' }}>
                    <span style={{ textDecoration: t.status === 'concluida' ? 'line-through' : undefined, color: t.status === 'concluida' ? 'var(--text-2)' : 'var(--text)' }}>
                      {t.n}. {t.title}
                    </span>
                    <span className="badge" style={{ fontSize: 11 }}>{TASK_STATUS_LABEL[t.status] ?? t.status}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}

          {content && content.todos.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={sectionTitle}>Pendências</h3>
              <ul style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 4 }}>
                {content.todos.map((td) => (
                  <li key={td.id} style={{ fontSize: 13, color: td.done ? 'var(--text-2)' : 'var(--text)', textDecoration: td.done ? 'line-through' : undefined }}>
                    {td.done ? '✓' : '○'} {td.text}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {content && content.questions.filter((q) => !q.answer).length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={sectionTitle}>Perguntas em aberto</h3>
              <ul style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 6 }}>
                {content.questions.filter((q) => !q.answer).map((q) => (
                  <li key={q.id} style={{ fontSize: 13, padding: '8px 10px', borderRadius: 8, background: '#1E1A12', border: '1px solid #4A3B17' }}>
                    {q.text}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {detailQ.isPending && <p style={{ margin: 0, fontSize: 12.5, color: 'var(--text-2)' }}>Carregando detalhes…</p>}
        </div>

        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, padding: '12px 18px', borderTop: '1px solid var(--border)', background: '#111318' }}>
          {c.column === 'pausado' && !isEpic && (
            <Link to={`${cardTo}#cont-t`} style={btnPrimary}>Continuar</Link>
          )}
          {c.column === 'revisao' && (
            <Link to={cardTo} style={btnPrimary}>Revisar e aprovar</Link>
          )}
          <Link to={cardTo} style={btn}>Abrir card completo</Link>
        </div>
      </aside>
    </div>
  )
}
