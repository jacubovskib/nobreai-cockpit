import { Link, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { useMembers, useProjects, useSettings } from '../queries'
import { COLUMNS, type Card, type Column } from '../types'
import { CUSTO_RESTRITO, agente, ultimoAgente, PRIORITY_LABEL, SyncNotice, TYPE_ICON, TYPE_LABEL, input, label, usd } from '../ui'

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

// Minutos desde a última notícia do dev, se passou do limite do time; senão null.
function staleMinutes(card: Card, staleAfterMin: number | undefined, now: number) {
  if (card.column !== 'em_andamento' || !card.dev.last_seen || !staleAfterMin) return null
  const min = Math.floor((now - new Date(card.dev.last_seen).getTime()) / 60000)
  return min > staleAfterMin ? min : null
}

// Ao vivo só vale com a sincronização ativa e notícia recente do dispositivo:
// sem notícia, o "ao vivo" do último retrato pode estar velho.
function liveNow(card: Card, staleAfterMin: number | undefined, now: number) {
  if (!card.live || !card.synced || !card.dev.last_seen) return false
  if (!staleAfterMin) return true
  return now - new Date(card.dev.last_seen).getTime() <= staleAfterMin * 60000
}

function BoardCard({ card, memberName, ownerName, project, staleAfterMin, now }: {
  card: Card; memberName: string | null; ownerName: string | null; project: string; staleAfterMin?: number; now: number
}) {
  const stale = staleMinutes(card, staleAfterMin, now)
  const open = card.open_questions ?? 0
  const forProduct = card.open_questions_for_product ?? 0
  return (
    <article aria-label={`${card.key} ${card.title.value}`} style={{
      display: 'flex', flexDirection: 'column', gap: 8, padding: 14, borderRadius: 10, background: 'var(--surface)',
      border: `1px solid ${forProduct > 0 ? 'var(--warn)' : 'var(--border)'}`, opacity: card.canceled_at ? 0.6 : 1,
    }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
        <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{card.key}</span>
        {project && <span className="badge">{project}</span>}
      </div>
      {card.story_key && (
        <div style={{ fontSize: 12 }}>
          <Link to={`/historia/${encodeURIComponent(card.story_key)}`} className="badge" style={{ textDecoration: 'none' }}>{card.story_key}</Link>
        </div>
      )}
      {card.local_key && ownerName && (
        <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{agente(ultimoAgente(card))?.nome ? `${agente(ultimoAgente(card))?.nome} ` : ''}de {ownerName} · {card.local_key}</span>
      )}
      <Link to={`/card/${card.key}`} style={{ fontSize: 14.5, fontWeight: 500, color: 'var(--text)', textDecoration: 'none', lineHeight: 1.35 }}>
        {card.title.value}
      </Link>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, fontSize: 12, color: 'var(--text-2)' }}>
        <span><span aria-hidden="true">{TYPE_ICON[card.type]}</span> {TYPE_LABEL[card.type]}</span>
        {card.priority !== 'media' && <span>{PRIORITY_LABEL[card.priority]}</span>}
        {card.points != null && <span className="badge" title="pontos">{card.points.toLocaleString('pt-BR')}</span>}
        {(card.labels ?? []).map((l) => <span key={l} className="badge">{l}</span>)}
      </div>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 12px', fontSize: 12, color: 'var(--text-2)', paddingTop: 6, borderTop: '1px solid var(--border)' }}>
        <span>{memberName ?? 'sem responsável'}</span>
        <span>{card.dev.last_seen ? `notícia do dev em ${new Date(card.dev.last_seen).toLocaleDateString('pt-BR')}` : 'sem notícia do dev'}</span>
      </div>
      {stale != null && (
        <span style={{ fontSize: 12, color: 'var(--warn)', fontWeight: 600 }}>
          <span aria-hidden="true">⚠</span>{' '}<span>Em andamento · sem notícia há {stale} min</span>
        </span>
      )}
      {liveNow(card, staleAfterMin, now) && <span style={{ fontSize: 12, color: 'var(--ok)' }}>● sessão ao vivo</span>}
      {card.dev.cost_restricted
        ? <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{CUSTO_RESTRITO}</span>
        : card.dev.cost_usd != null && <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{usd(card.dev.cost_usd)}</span>}
      {open > 0 && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, fontSize: 12 }}>
          <span>{plural(open, 'pergunta aberta', 'perguntas abertas')}</span>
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
  const settings = useSettings()
  const now = Date.now()

  const qs = new URLSearchParams()
  if (projeto) qs.set('project', projeto)
  if (responsavel) qs.set('assignee', responsavel)
  if (cancelados) qs.set('canceled', '1')
  const query = qs.toString()
  const cards = useQuery({
    queryKey: ['cards', query],
    queryFn: () => teamApi<Card[]>(`/api/cards${query ? `?${query}` : ''}`),
  })

  function setParam(k: string, v: string) {
    const next = new URLSearchParams(params)
    if (v) next.set(k, v)
    else next.delete(k)
    setParams(next)
  }

  const memberName = (id: number | null) => (id == null ? null : members.data?.find((m) => m.id === id)?.name ?? `membro ${id}`)
  const projectName = (id: number | null) => (id == null ? '' : projects.data?.find((p) => p.id === id)?.name ?? '')
  const list = cards.data ?? []

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 14, alignItems: 'flex-end' }}>
        <h1 style={{ fontSize: 22, marginRight: 'auto' }}>Board dos agentes</h1>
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
      <SyncNotice />
      {cards.isError && <p role="alert" style={{ color: 'var(--err)', margin: 0 }}>{errText(cards.error)}</p>}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 14, alignItems: 'start' }}>
        {COLUMNS.map((col) => {
          const inCol = list.filter((c) => c.column === (col.id as Column))
          return (
            <section key={col.id} aria-label={col.label} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <h2 style={{ fontSize: 13, display: 'flex', alignItems: 'center', gap: 8 }}>
                <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="3.5" fill={col.dot} /></svg>
                {col.label}
              </h2>
              {inCol.map((c) => (
                <BoardCard key={c.key} card={c} memberName={memberName(c.assignee_id)} ownerName={memberName(c.owner_member_id ?? null)}
                  project={projeto ? '' : projectName(c.project_id)}
                  staleAfterMin={settings.data?.stale_after_min} now={now} />
              ))}
              {inCol.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)', fontSize: 12.5 }}>Nenhum card.</p>}
            </section>
          )
        })}
      </div>
    </div>
  )
}
