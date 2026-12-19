import { Link } from 'react-router-dom'
import { IconAlert, IconChevronRight } from '../../icons'
import { staleText } from '../../signal'
import type { Card, CardTriage, Member, SprintBoard } from '../../types'
import { Avatar, Badge, Panel, Progress, buttonClass, ultimoAgente } from '../../ui'
import { AgentTag } from './AgentTag'

const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const linkDe = (c: Pick<Card, 'key' | 'is_item'>) => `/${c.is_item ? 'historia' : 'card'}/${encodeURIComponent(c.key)}`

// Ao vivo só vale com a sincronização ativa e notícia recente do dispositivo
// (mesma regra do Board dos agentes): o "ao vivo" do último retrato pode estar velho.
export function aoVivo(c: Card, staleAfterMin: number | undefined, now: number) {
  if (!c.live || !c.synced || !c.dev.last_seen || c.canceled_at) return false
  if (!staleAfterMin) return true
  return now - new Date(c.dev.last_seen).getTime() <= staleAfterMin * 60_000
}

export function AgentesAoVivo({ cards, membros, staleAfterMin, now, carregando, erro }: {
  cards: Card[]; membros: Member[]; staleAfterMin?: number; now: number; carregando: boolean; erro: boolean
}) {
  const vivos = cards.filter((c) => aoVivo(c, staleAfterMin, now))
  return (
    <Panel aria-label="Agentes ao vivo" title={<span className="team-row"><span aria-hidden="true" className="team-dot team-dot-live" />Agentes ao vivo</span>}
      actions={<Link to="/agentes" className={buttonClass('ghost', 'xs')}>Ver board<IconChevronRight size={12} /></Link>}>
      {erro && <p className="team-pulse-note">Não foi possível carregar os cards.</p>}
      {!erro && carregando && <p className="team-pulse-note">Carregando…</p>}
      {!erro && !carregando && vivos.length === 0 && <p className="team-pulse-note">Nenhuma sessão de agente ao vivo agora.</p>}
      {vivos.length > 0 && (
        <ul className="team-pulse-live-grid">
          {vivos.map((c) => {
            const donoId = c.owner_member_id ?? c.assignee_id
            const dono = donoId == null ? undefined : membros.find((m) => m.id === donoId)
            const nome = donoId == null ? 'sem responsável' : dono?.name ?? `membro ${donoId}`
            return (
              <li key={c.key} className="team-pulse-live-card">
                <div className="team-pulse-action-head">
                  <AgentTag agent={ultimoAgente(c)} />
                  <span className="team-mono team-faint">{c.local_key ? `${c.key} · ${c.local_key}` : c.key}</span>
                </div>
                <Link to={`/card/${encodeURIComponent(c.key)}`} className="team-pulse-action-title">{c.title.value}</Link>
                {c.dev.where_stopped && <p className="team-pulse-stopped">{c.dev.where_stopped}</p>}
                <div className="team-pulse-live-foot">
                  {donoId != null && <Avatar id={donoId} name={nome} size="xs" />}
                  <span className="team-truncate">{nome}</span>
                  {c.story_key && <Link to={`/historia/${encodeURIComponent(c.story_key)}`} className="team-pulse-story-link">{`história ${c.story_key}`}</Link>}
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </Panel>
  )
}

// Progresso do épico pelos filhos concluídos. A lista de cards não traz children
// (só o detalhe traz): os filhos são os cards da lista com parent_id do épico.
export function progressoEpico(epico: Card, cards: Card[]) {
  const filhos = epico.children ?? cards.filter((c) => c.parent_id === epico.id && !c.canceled_at)
  return { feitos: filhos.filter((f) => f.column === 'concluido').length, total: filhos.length }
}

export function Epicos({ cards, carregando, erro }: { cards: Card[]; carregando: boolean; erro: boolean }) {
  // Épico já concluído sai da lista: aqui interessa o que está em curso.
  const epicos = cards.filter((c) => c.type === 'epico' && !c.canceled_at && c.column !== 'concluido')
  return (
    <Panel aria-label="Épicos" title="Épicos">
      {erro && <p className="team-pulse-note">Não foi possível carregar os épicos.</p>}
      {!erro && carregando && <p className="team-pulse-note">Carregando…</p>}
      {!erro && !carregando && epicos.length === 0 && <p className="team-pulse-note">Nenhum épico em andamento.</p>}
      {epicos.length > 0 && (
        <ul className="team-pulse-rows">
          {epicos.map((e) => {
            const p = progressoEpico(e, cards)
            return (
              <li key={e.key} className="team-pulse-epic">
                <div className="team-pulse-epic-head">
                  <Link to={linkDe(e)} className="team-pulse-row-title team-truncate">{e.title.value}</Link>
                  <span className="team-mono team-faint">{e.key}</span>
                  <span className="team-pulse-epic-count team-num">
                    {p.total === 0 ? 'sem filhos' : `${p.feitos} de ${p.total} ${p.total === 1 ? 'concluído' : 'concluídos'}`}
                  </span>
                </div>
                <Progress value={p.feitos} max={p.total} tone="ok" label={`Progresso de ${e.key}`} />
              </li>
            )
          })}
        </ul>
      )}
    </Panel>
  )
}

// Atenção: cards sem notícia do sprint e retornos de agente que produto ainda não viu.
export function Atencao({ board, triagens }: { board: SprintBoard | null; triagens: CardTriage[] }) {
  const at = board?.attention
  const parados = (board?.items ?? []).filter((i) => i.signal.kind === 'sem_noticia')
  const nParados = at?.stale_cards ?? 0
  const vazio = nParados === 0 && triagens.length === 0
  return (
    <Panel aria-label="Atenção" title="Atenção" actions={vazio ? undefined : <Badge tone="warn">{nParados + triagens.length}</Badge>}>
      {vazio && <p className="team-pulse-note">Nada pedindo atenção agora.</p>}
      {!vazio && (
        <ul className="team-pulse-rows">
          {nParados > 0 && (
            <li className="team-pulse-attn">
              <span className="team-pulse-attn-icon"><IconAlert size={14} /></span>
              <div className="team-pulse-attn-body">
                <span>{`${plural(nParados, 'card sem notícia', 'cards sem notícia')}${at?.stale_max_s != null ? ` ${staleText(at.stale_max_s)}` : ''}`}</span>
                {parados.map((i) => (
                  <Link key={i.key} to={`/historia/${encodeURIComponent(i.key)}`} className="team-pulse-attn-link">
                    <span className="team-mono">{i.key}</span> {i.title}
                  </Link>
                ))}
                {parados.length === 0 && <Link to="/sprint" className="team-pulse-attn-link">Ver no sprint ativo</Link>}
              </div>
            </li>
          )}
          {triagens.map((t) => (
            <li key={t.id} className="team-pulse-attn">
              <span className="team-pulse-attn-icon"><IconAlert size={14} /></span>
              <div className="team-pulse-attn-body">
                <span>{t.status === 'error' ? 'Triagem com erro' : 'Retorno de agente não visto'}{t.assignee_name ? ` · ${t.assignee_name}` : ''}</span>
                <Link to={`/card/${encodeURIComponent(t.card_key)}`} className="team-pulse-attn-link">
                  <span className="team-mono">{t.card_key}</span> {t.card_title}
                </Link>
                <Link to="/chat" className="team-pulse-attn-link">Abrir no Assistente</Link>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
