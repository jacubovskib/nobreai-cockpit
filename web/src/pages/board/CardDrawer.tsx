import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { patch } from '../../api/client'
import { useCard, useCards } from '../../api/queries'
import type { CardSummary, CardType, Column, Priority, Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { AgentSwatch } from '../../ui/AgentSwatch'
import { Credits, Money } from '../../ui/Money'
import { ProjectTag } from '../../ui/ProjectTag'
import { ReadinessPips } from '../../ui/ReadinessPips'
import { COLUMNS, PRIORITY_COLOR, PRIORITY_LABEL, PRIORITY_ORDER, TYPE_COLOR, TYPE_ICON, TYPE_LABEL, manualLabel } from '../boardModel'
import { FIELD_LABEL, useDrafts, type Field, type Lost } from './useDrafts'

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

const textArea: React.CSSProperties = { ...fieldSelect, padding: '8px 10px', fontSize: 13, lineHeight: 1.45, resize: 'vertical' }
const fieldLabel: React.CSSProperties = { display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }

const TASK_STATUS_LABEL: Record<string, string> = {
  a_fazer: 'A fazer',
  em_andamento: 'Andamento',
  em_revisao: 'Revisão',
  concluida: 'Concluída',
}

export function CardDrawer({
  summary, projects, onClose, onLost,
}: {
  summary: CardSummary; projects: Project[]; onClose: () => void; onLost: (lost: Lost) => void
}) {
  const withP = useWithProject()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const detailQ = useCard(summary.key)
  const detail = detailQ.data
  const c = detail ?? summary
  const [error, setError] = useState('')
  const allCards = useCards().data

  // Um PATCH por vez: o servidor regrava o card inteiro, e dois juntos se apagariam.
  const queue = useRef<Promise<unknown>>(Promise.resolve())
  const send = (body: Record<string, unknown>) => {
    const sent = queue.current.then(() => patch(`/api/cards/${summary.key}`, body)).then((r) => {
      qc.invalidateQueries({ queryKey: ['cards'] })
      qc.invalidateQueries({ queryKey: ['card', summary.key] })
      qc.invalidateQueries({ queryKey: ['overview'] })
      return r
    })
    queue.current = sent.catch(() => {})
    return sent
  }

  const update = useMutation({
    mutationFn: send,
    onSuccess: () => setError(''),
    onError: (e: Error) => setError(e.message),
  })

  const drafts = useDrafts({
    title: c.title,
    goal: c.goal ?? '',
    done_when: c.done_when ?? '',
    assignee: c.assignee ?? '',
    points: c.points != null ? String(c.points) : '',
  }, send, onLost)
  const refused = Object.entries(drafts.refused) as [Field, string][]
  const bind = (f: Field) => ({
    value: drafts.value[f],
    onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => drafts.set(f, e.target.value),
    onBlur: () => { void drafts.commit(f) },
  })
  const onEnter = (f: Field) => (e: React.KeyboardEvent) => { if (e.key === 'Enter') void drafts.commit(f) }

  // Toda saída pelo painel passa aqui: grava o que foi digitado e só então sai.
  // Se o servidor recusar, o painel fica, com o texto e o motivo.
  const leaving = useRef(false)
  const leave = async (then: () => void) => {
    if (leaving.current) return
    leaving.current = true
    let ok = true
    while (ok && drafts.dirty()) ok = await drafts.flush()
    leaving.current = false
    // Outro card pode ter tomado o lugar enquanto gravava: não fecha o dele.
    if (ok && drafts.alive.current) then()
  }
  const close = () => { void leave(onClose) }
  const linkOut = (to: string) => (e: React.MouseEvent) => {
    // Abrir em outra aba não tira o painel da tela.
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || !drafts.dirty()) return
    e.preventDefault()
    void leave(() => navigate(to))
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') close() }
    const onUnload = (e: BeforeUnloadEvent) => {
      if (!drafts.dirty()) return
      e.preventDefault()
      e.returnValue = '' // navegadores antigos só pedem confirmação com isto
    }
    document.addEventListener('keydown', onKey)
    window.addEventListener('beforeunload', onUnload)
    return () => {
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('beforeunload', onUnload)
    }
  })

  const project = projects.find((p) => p.id === c.project_id) ?? null
  const isEpic = c.type === 'epico'
  const cardTo = withP(`/cards/${summary.key}`)
  const totals = detail?.totals ?? summary.totals
  const readiness = detail?.readiness ?? summary.readiness
  const content = detail?.content
  const typeColor = TYPE_COLOR[c.type] ?? 'var(--text-2)'

  const parentKey = c.parent_key ?? ''
  const epics = (allCards ?? []).filter((e) => e.type === 'epico' && e.key !== summary.key && (e.column !== 'concluido' || e.key === parentKey))
  // Épico arquivado (ou lista ainda não carregada): o atual aparece assim mesmo.
  const missingParent = parentKey !== '' && !epics.some((e) => e.key === parentKey)

  return (
    <div
      className="board-drawer-backdrop"
      role="presentation"
      onMouseDown={(e) => { if (e.target === e.currentTarget) close() }}
    >
      <aside className="board-drawer" aria-label={`Detalhes do card ${summary.key}`}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, padding: '14px 18px', borderBottom: '1px solid var(--border)' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
            <span style={{ color: typeColor, fontSize: 13 }} aria-hidden="true">{TYPE_ICON[c.type] ?? '●'}</span>
            <span className="mono" style={{ fontSize: 13, fontWeight: 600, color: 'var(--text)' }}>{summary.team_key ?? summary.key}</span>
            {project && <ProjectTag project={project} projects={projects} />}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Link to={cardTo} onClick={linkOut(cardTo)} style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }}>Abrir página ↗</Link>
            <button type="button" style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }} onClick={close}>Fechar</button>
          </div>
        </div>

        {(error || refused.length > 0) && (
          <div role="alert" style={{ display: 'flex', flexDirection: 'column', alignItems: 'flex-start', gap: 6, padding: '10px 18px', borderBottom: '1px solid var(--border)', fontSize: 13, color: 'var(--err)' }}>
            {error && <span>{error}</span>}
            {refused.map(([f, message]) => <span key={f}>{FIELD_LABEL[f]} não foi salvo: {message}</span>)}
            {refused.length > 0 && (
              <button type="button" style={{ ...btn, minHeight: 28, fontSize: 12 }} onClick={() => { drafts.discard(); onClose() }}>Fechar sem salvar</button>
            )}
          </div>
        )}

        <div className="scroll-list" style={{ flex: 1, minHeight: 0, overflowY: 'auto', padding: '16px 18px', display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <input
              aria-label="Título do card"
              type="text"
              {...bind('title')}
              onKeyDown={onEnter('title')}
              style={{ ...fieldSelect, fontSize: 18, fontWeight: 600 }}
            />
            {summary.parent_key && (
              <Link to={withP(`/cards/${summary.parent_key}`)} onClick={linkOut(withP(`/cards/${summary.parent_key}`))} style={{ alignSelf: 'flex-start', fontSize: 12, padding: '2px 8px', borderRadius: 6, background: 'rgba(167, 139, 250, 0.14)', border: '1px solid rgba(167, 139, 250, 0.35)', color: '#D8CCFF', textDecoration: 'none' }}>
                ◆ {summary.parent_title || summary.parent_key}
              </Link>
            )}
          </div>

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
                {...bind('points')}
                onKeyDown={onEnter('points')}
                placeholder="—"
                style={fieldSelect}
              />
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--text-2)' }}>
              Pessoa
              <input
                aria-label="Pessoa responsável"
                type="text"
                {...bind('assignee')}
                onKeyDown={onEnter('assignee')}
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
            {!isEpic && (
              <label style={{ ...fieldLabel, gridColumn: '1 / -1' }}>
                Épico
                <select
                  aria-label="Épico do card"
                  value={parentKey}
                  disabled={update.isPending}
                  onChange={(e) => update.mutate({ parent_key: e.target.value })}
                  style={fieldSelect}
                >
                  <option value="">sem épico</option>
                  {missingParent && <option value={parentKey}>{parentKey}{summary.parent_title ? ` · ${summary.parent_title}` : ''}</option>}
                  {epics.map((e) => <option key={e.key} value={e.key}>{e.key} · {e.title}</option>)}
                </select>
              </label>
            )}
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

          <label style={fieldLabel}>
            <span style={sectionTitle}>Objetivo</span>
            <textarea aria-label="Objetivo do card" rows={3} {...bind('goal')} style={textArea} />
          </label>

          <label style={fieldLabel}>
            <span style={sectionTitle}>Pronto quando</span>
            <textarea aria-label="Pronto quando" rows={3} {...bind('done_when')} style={textArea} />
          </label>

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
            <Link to={`${cardTo}#cont-t`} onClick={linkOut(`${cardTo}#cont-t`)} style={btnPrimary}>Continuar</Link>
          )}
          {c.column === 'revisao' && (
            <Link to={cardTo} onClick={linkOut(cardTo)} style={btnPrimary}>Revisar e aprovar</Link>
          )}
          <Link to={cardTo} onClick={linkOut(cardTo)} style={btn}>Abrir card completo</Link>
        </div>
      </aside>
    </div>
  )
}
