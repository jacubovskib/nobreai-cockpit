import { Link, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { useMembers, useProjects, useSettings } from '../queries'
import { COLUMNS, type Card, type Column } from '../types'
import { Avatar, Badge, CUSTO_RESTRITO, agente, ultimoAgente, PRIORITY_LABEL, SyncNotice, TYPE_ICON, TYPE_LABEL, usd } from '../ui'
import { IconQuestion } from '../icons'
import '../styles/agents.css'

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

// Agente com a cor dele; a cor é dado (vem de agente()), por isso fica em linha.
function AgentTag({ nome, cor }: { nome: string; cor: string }) {
  return (
    <span className="team-agent-tag" style={{ color: cor }}>
      <span className="team-dot" style={{ background: cor }} aria-hidden="true" />
      {nome}
    </span>
  )
}

function BoardCard({ card, memberName, ownerName, project, staleAfterMin, now }: {
  card: Card; memberName: string | null; ownerName: string | null; project: string; staleAfterMin?: number; now: number
}) {
  const stale = staleMinutes(card, staleAfterMin, now)
  const open = card.open_questions ?? 0
  const forProduct = card.open_questions_for_product ?? 0
  const ag = agente(ultimoAgente(card))
  const live = liveNow(card, staleAfterMin, now)
  const cls = ['team-agent-card', forProduct > 0 && 'team-agent-card-ask', card.canceled_at && 'team-agent-card-off'].filter(Boolean).join(' ')
  return (
    <article aria-label={`${card.key} ${card.title.value}`} className={cls}>
      <div className="team-agent-card-top">
        <span className="team-mono team-agent-key">{card.key}</span>
        {card.story_key && (
          <Link to={`/historia/${encodeURIComponent(card.story_key)}`} className="team-badge team-badge-brand team-mono team-agent-story">{card.story_key}</Link>
        )}
        {project && <Badge className="team-agent-project">{project}</Badge>}
      </div>
      <Link to={`/card/${card.key}`} className="team-agent-title">{card.title.value}</Link>
      {card.dev.where_stopped && <p className="team-agent-stopped" title="Onde parou">{card.dev.where_stopped}</p>}
      {(ag || (card.local_key && ownerName)) && (
        <div className="team-agent-line">
          {ag && <AgentTag nome={ag.nome} cor={ag.cor} />}
          {card.local_key && ownerName && <>{' '}<span className="team-mono team-muted">de {ownerName} · {card.local_key}</span></>}
        </div>
      )}
      <div className="team-agent-meta">
        <span><span aria-hidden="true">{TYPE_ICON[card.type]}</span> {TYPE_LABEL[card.type]}</span>
        {card.priority !== 'media' && <span>{PRIORITY_LABEL[card.priority]}</span>}
        {card.points != null && <Badge title="pontos">{card.points.toLocaleString('pt-BR')}</Badge>}
        {(card.labels ?? []).map((l) => <Badge key={l}>{l}</Badge>)}
        {card.canceled_at && <Badge tone="err">cancelado</Badge>}
      </div>
      {live && (
        <span className="team-agent-live"><span className="team-dot team-dot-live" aria-hidden="true" /><span>sessão ao vivo</span></span>
      )}
      {stale != null && (
        <span className="team-agent-alert">
          <span aria-hidden="true">⚠</span>{' '}<span>Em andamento · sem notícia há {stale} min</span>
        </span>
      )}
      {open > 0 && (
        <div className="team-agent-questions">
          <IconQuestion size={13} />
          <span>{plural(open, 'pergunta aberta', 'perguntas abertas')}</span>
          {forProduct > 0 && (
            <span className="team-agent-ask">{forProduct === 1 ? '1 espera produto' : `${forProduct} esperam produto`}</span>
          )}
        </div>
      )}
      <div className="team-agent-foot">
        {memberName != null && card.assignee_id != null && <Avatar id={card.assignee_id} name={memberName} size="xs" />}
        <span className={memberName ? undefined : 'team-faint'}>{memberName ?? 'sem responsável'}</span>
        <span className="team-agent-seen">{card.dev.last_seen ? `notícia do dev em ${new Date(card.dev.last_seen).toLocaleDateString('pt-BR')}` : 'sem notícia do dev'}</span>
        {card.dev.cost_restricted
          ? <span className="team-agent-cost">{CUSTO_RESTRITO}</span>
          : card.dev.cost_usd != null && <span className="team-mono team-agent-cost">{usd(card.dev.cost_usd)}</span>}
      </div>
    </article>
  )
}

export function Board() {
  const [params, setParams] = useSearchParams()
  const projeto = params.get('projeto') ?? ''
  const responsavel = params.get('responsavel') ?? ''
  const cancelados = params.get('cancelados') === '1'
  // Agente e "só ao vivo" filtram no cliente: saem do retrato do dev, que a busca do servidor não filtra.
  const filtroAgente = params.get('agente') ?? ''
  const soVivo = params.get('vivo') === '1'
  const projects = useProjects()
  const members = useMembers()
  const settings = useSettings()
  const now = Date.now()
  const staleAfterMin = settings.data?.stale_after_min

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
  const nomeAgente = (c: Card) => agente(ultimoAgente(c))?.nome ?? ''
  // Só os agentes que aparecem nos cards carregados viram opção de filtro.
  const agentes = new Map<string, string>()
  for (const c of list) {
    const a = agente(ultimoAgente(c))
    if (a) agentes.set(a.nome, a.cor)
  }
  // Filtro guardado na URL que não existe mais nos cards continua visível, para dar para desligar.
  if (filtroAgente && !agentes.has(filtroAgente)) agentes.set(filtroAgente, 'var(--text-2)')
  const vivos = list.filter((c) => liveNow(c, staleAfterMin, now)).length
  const shown = list.filter((c) => (!filtroAgente || nomeAgente(c) === filtroAgente) && (!soVivo || liveNow(c, staleAfterMin, now)))
  const filtrado = filtroAgente !== '' || soVivo

  return (
    <div className="team-page team-agents">
      <div className="team-page-head">
        <div>
          <div className="team-agents-title">
            <h1 className="team-page-title">Board dos agentes</h1>
            <Badge>{filtrado ? `${shown.length} de ${plural(list.length, 'card', 'cards')}` : plural(list.length, 'card', 'cards')}</Badge>
            <Badge tone={vivos > 0 ? 'ok' : 'neutral'}>
              <span className={vivos > 0 ? 'team-dot team-dot-live' : 'team-dot'} aria-hidden="true" />
              {vivos} ao vivo
            </Badge>
          </div>
          <p className="team-page-sub">Estado dos cards de engenharia, como chega dos Cockpits dos devs.</p>
        </div>
      </div>
      <div className="team-agents-filters">
        <div className="team-agents-field">
          <label className="team-field-label" htmlFor="f-projeto">Projeto</label>
          <select id="f-projeto" className="team-input" value={projeto} onChange={(e) => setParam('projeto', e.target.value)}>
            <option value="">Todos</option>
            {(projects.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </div>
        <div className="team-agents-field">
          <label className="team-field-label" htmlFor="f-resp">Responsável</label>
          <select id="f-resp" className="team-input" value={responsavel} onChange={(e) => setParam('responsavel', e.target.value)}>
            <option value="">Todos</option>
            {(members.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        </div>
        {agentes.size > 0 && (
          <div className="team-agents-chips" role="group" aria-label="Agente">
            <span className="team-eyebrow" aria-hidden="true">Agente</span>
            <button type="button" className="team-chip" aria-pressed={filtroAgente === ''} onClick={() => setParam('agente', '')}>Todos</button>
            {[...agentes].map(([nome, cor]) => (
              <button key={nome} type="button" className="team-chip" aria-pressed={filtroAgente === nome}
                onClick={() => setParam('agente', filtroAgente === nome ? '' : nome)}>
                <span className="team-dot" style={{ background: cor }} aria-hidden="true" />{nome}
              </button>
            ))}
          </div>
        )}
        <div className="team-agents-chips">
          <button type="button" className="team-chip" aria-pressed={soVivo} onClick={() => setParam('vivo', soVivo ? '' : '1')}>
            <span className="team-dot team-dot-ok" aria-hidden="true" />Só ao vivo
          </button>
          <label className="team-agents-check">
            <input type="checkbox" checked={cancelados} onChange={(e) => setParam('cancelados', e.target.checked ? '1' : '')} />
            Cancelados
          </label>
        </div>
      </div>
      <SyncNotice />
      {cards.isError && <p role="alert" className="team-agents-error">{errText(cards.error)}</p>}
      <div className="team-agents-cols">
        {COLUMNS.map((col) => {
          const inCol = shown.filter((c) => c.column === (col.id as Column))
          return (
            <section key={col.id} aria-label={col.label} className="team-agents-col">
              <div className="team-agents-col-head">
                <span className="team-dot" style={{ background: col.dot }} aria-hidden="true" />
                <h2 className="team-agents-col-title">{col.label}</h2>
                <span className="team-num team-agents-col-count" title={plural(inCol.length, 'card', 'cards')}>{inCol.length}</span>
              </div>
              {inCol.map((c) => (
                <BoardCard key={c.key} card={c} memberName={memberName(c.assignee_id)} ownerName={memberName(c.owner_member_id ?? null)}
                  project={projeto ? '' : projectName(c.project_id)}
                  staleAfterMin={staleAfterMin} now={now} />
              ))}
              {inCol.length === 0 && <p className="team-agents-none">Nenhum card.</p>}
            </section>
          )
        })}
      </div>
    </div>
  )
}
