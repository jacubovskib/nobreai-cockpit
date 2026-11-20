import { Link, useSearchParams } from 'react-router-dom'
import { useQueries, useQuery } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { cardDetailQuery, useMembers, useProjects } from '../queries'
import { COLUMNS, type Card, type Column, type Question } from '../types'
import { input, label } from '../ui'

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

function BoardCard({ card, memberName, questions, project }: {
  card: Card; memberName: string | null; questions: Question[] | undefined; project: string
}) {
  const open = (questions ?? []).filter((q) => q.answer === '')
  const forProduct = open.filter((q) => q.addressed_to === 'product').length
  return (
    <article aria-label={`${card.key} ${card.title.value}`} style={{
      display: 'flex', flexDirection: 'column', gap: 8, padding: 14, borderRadius: 10, background: '#181B22',
      border: `1px solid ${forProduct > 0 ? '#5a4510' : '#262A33'}`, opacity: card.canceled_at ? 0.6 : 1,
    }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
        <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{card.key}</span>
        {project && <span className="badge">{project}</span>}
      </div>
      <Link to={`/card/${card.key}`} style={{ fontSize: 14.5, fontWeight: 500, color: 'var(--text)', textDecoration: 'none', lineHeight: 1.35 }}>
        {card.title.value}
      </Link>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 12px', fontSize: 12, color: 'var(--text-2)', paddingTop: 6, borderTop: '1px solid var(--border)' }}>
        <span>{memberName ?? 'sem responsável'}</span>
        <span>{card.dev.last_seen ? `notícia do dev em ${new Date(card.dev.last_seen).toLocaleDateString('pt-BR')}` : 'sem notícia do dev'}</span>
      </div>
      {open.length > 0 && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, fontSize: 12 }}>
          <span>{plural(open.length, 'pergunta aberta', 'perguntas abertas')}</span>
          {forProduct > 0 && (
            <span style={{ color: 'var(--warn)', fontWeight: 600 }}>
              {forProduct === 1 ? '1 espera produto' : `${forProduct} esperam produto`}
            </span>
          )}
        </div>
      )}
      {card.canceled_at && <span className="badge">cancelado</span>}
    </article>
  )
}

export function Board() {
  const [params, setParams] = useSearchParams()
  const projeto = params.get('projeto') ?? ''
  const responsavel = params.get('responsavel') ?? ''
  const cancelados = params.get('cancelados') === '1'
  const projects = useProjects()
  const members = useMembers()

  const qs = new URLSearchParams()
  if (projeto) qs.set('project', projeto)
  if (responsavel) qs.set('assignee', responsavel)
  if (cancelados) qs.set('canceled', '1')
  const query = qs.toString()
  const cards = useQuery({
    queryKey: ['cards', query],
    queryFn: () => teamApi<Card[]>(`/api/cards${query ? `?${query}` : ''}`),
  })
  // A lista não traz as perguntas; busca o detalhe de cada card (time pequeno).
  const details = useQueries({ queries: (cards.data ?? []).map((c) => cardDetailQuery(c.key)) })

  function setParam(k: string, v: string) {
    const next = new URLSearchParams(params)
    if (v) next.set(k, v)
    else next.delete(k)
    setParams(next)
  }

  const memberName = (id: number | null) => (id == null ? null : members.data?.find((m) => m.id === id)?.name ?? `membro ${id}`)
  const projectName = (id: number) => projects.data?.find((p) => p.id === id)?.name ?? ''
  const list = cards.data ?? []

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 14, alignItems: 'flex-end' }}>
        <h1 style={{ fontSize: 22, marginRight: 'auto' }}>Board</h1>
        <div>
          <label style={label} htmlFor="f-projeto">Projeto</label>
          <select id="f-projeto" style={input} value={projeto} onChange={(e) => setParam('projeto', e.target.value)}>
            <option value="">Todos</option>
            {(projects.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </div>
        <div>
          <label style={label} htmlFor="f-resp">Responsável</label>
          <select id="f-resp" style={input} value={responsavel} onChange={(e) => setParam('responsavel', e.target.value)}>
            <option value="">Todos</option>
            {(members.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        </div>
        <label style={{ display: 'flex', gap: 6, alignItems: 'center', minHeight: 36 }}>
          <input type="checkbox" checked={cancelados} onChange={(e) => setParam('cancelados', e.target.checked ? '1' : '')} />
          Cancelados
        </label>
      </div>
      {cards.isError && <p role="alert" style={{ color: 'var(--err)', margin: 0 }}>{errText(cards.error)}</p>}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 14, alignItems: 'start' }}>
        {COLUMNS.map((col) => {
          const inCol = list.map((c, i) => ({ c, i })).filter(({ c }) => c.column === (col.id as Column))
          return (
            <section key={col.id} aria-label={col.label} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <h2 style={{ fontSize: 13, display: 'flex', alignItems: 'center', gap: 8 }}>
                <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="3.5" fill={col.dot} /></svg>
                {col.label}
              </h2>
              {inCol.map(({ c, i }) => (
                <BoardCard key={c.key} card={c} memberName={memberName(c.assignee_id)}
                  questions={details[i]?.data?.questions} project={projeto ? '' : projectName(c.project_id)} />
              ))}
              {inCol.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)', fontSize: 12.5 }}>Nenhum card.</p>}
            </section>
          )
        })}
      </div>
    </div>
  )
}
