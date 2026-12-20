import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { copyText } from '../clipboard'
import { ago } from '../signal'
import type { CostView, Effort, ImplView, Member, StoryView } from '../types'
import { Badge, Button, CUSTO_RESTRITO, Panel, agente, duration, ultimoAgente, usd, type Tone } from '../ui'
import '../styles/story.css'
import { Dialogo } from './Actions'

const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const parcial = (dica: string) => <span title={dica} className="team-note team-partial">parcial</span>

export const NOTA_MARKDOWN = 'O markdown leva história, critérios, decisões e perguntas abertas. Cole no ChatGPT, Gemini ou qualquer assistente.'
export const PRODUTO_VE = 'Sobe para o servidor do time: título, onde parei, plano, decisões, perguntas e custo. Prompts, transcript, comandos e código ficam na máquina do dev.'

function Bloco({ nome, children }: { nome: string; children: ReactNode }) {
  return (
    <Panel aria-label={nome} title={nome} className="team-side-block">
      {children}
    </Panel>
  )
}

const TOM_IMPL: Partial<Record<ImplView['status'], Tone>> = { ao_vivo: 'ok', sem_noticia: 'warn', revisao: 'review', concluido: 'ok', em_andamento: 'brand' }

function estadoTexto(c: ImplView, now: Date): string {
  if (c.canceled_at) return 'cancelado'
  switch (c.status) {
    case 'ao_vivo': return 'ao vivo'
    case 'sem_noticia': return c.dev.last_seen ? `sem notícia ${ago(c.dev.last_seen, now)}` : 'sem notícia'
    case 'pausado': return 'pausado'
    case 'revisao': return 'revisão'
    case 'concluido': return 'concluído'
    case 'backlog_do_dev': return 'backlog do dev'
    case 'em_andamento': return 'em andamento'
  }
  return c.status
}

// Barra do plano: uma parte por tarefa, preenchidas as concluídas. O texto ao lado já diz "N de M".
function BarraPlano({ c }: { c: ImplView }) {
  const tarefas = c.plan?.tasks.length ? c.plan.tasks : Array.from({ length: c.plan?.total ?? 0 }, (_, i) => ({ status: i < (c.plan?.done ?? 0) ? 'concluida' : 'a_fazer' }))
  return (
    <div aria-hidden="true" className="team-plan-segs">
      {tarefas.map((t, i) => {
        const feita = t.status === 'concluida'
        return <span key={i} data-testid="parte-plano" data-feita={String(feita)} className="team-plan-seg" />
      })}
    </div>
  )
}

function CardImpl({ c, proprio, nomeDe, now }: { c: ImplView; proprio: boolean; nomeDe: (id: number) => string; now: Date }) {
  const ag = agente(ultimoAgente(c))
  const dono = c.owner_member_id == null ? '' : nomeDe(c.owner_member_id)
  const quem = ag ? `${ag.nome}${dono ? ` de ${dono}` : ''}` : dono
  const sessoes = plural(c.sessions, 'sessão', 'sessões')
  const custo = c.dev.cost_restricted ? CUSTO_RESTRITO : c.dev.cost_usd != null ? usd(c.dev.cost_usd) : ''
  const linha = [quem, c.dev.blocked_by ? `${sessoes} · bloqueado por ${c.dev.blocked_by}` : sessoes, custo].filter(Boolean).join(' · ')
  return (
    <li className="team-impl">
      <div className="team-impl-head">
        {/* O item que é o próprio card (P2) já é esta página: a chave fica como texto. */}
        {proprio
          ? <span title={c.key} className="team-mono team-impl-key">{c.local_key || c.key}</span>
          : <Link to={`/card/${encodeURIComponent(c.key)}`} title={c.key} className="team-mono team-impl-key">{c.local_key || c.key}</Link>}
        <Badge tone={c.canceled_at ? 'neutral' : TOM_IMPL[c.status] ?? 'neutral'} className="team-impl-state">{estadoTexto(c, now)}</Badge>
      </div>
      <span className="team-impl-title">{c.title.value}</span>
      {c.dev.where_stopped.trim() && <span className="team-note">{`Onde parei: ${c.dev.where_stopped}`}</span>}
      {c.plan && c.plan.total > 0 && (
        <>
          <span className="team-note">{`Plano · ${c.plan.done} de ${c.plan.total} tarefas`}</span>
          <BarraPlano c={c} />
        </>
      )}
      {/* A cor do agente é dado: entra em linha. */}
      <span className="team-note" style={ag ? { color: ag.cor } : undefined}>{linha}</span>
    </li>
  )
}

// "Projetar implementação" é sempre informativo na web do time: só o dev dispara o agente.
// O nome entra sem artigo nem pronome, para não deduzir gênero.
function projetarTexto(s: StoryView, nomeDe: (id: number) => string): string {
  const primeiro = s.impl[0]
  if (primeiro) {
    const quem = primeiro.owner_member_id != null ? nomeDe(primeiro.owner_member_id) : s.item.assignee_id != null ? nomeDe(s.item.assignee_id) : ''
    return `Projetar implementação · já iniciado${quem ? ` por ${quem}` : ''}`
  }
  if (s.item.assignee_id != null) return `Projetar implementação · ${nomeDe(s.item.assignee_id)} inicia no próprio Cockpit`
  return 'Projetar implementação · atribua a alguém'
}

function Levar({ s, nomeDe }: { s: StoryView; nomeDe: (id: number) => string }) {
  const [copia, setCopia] = useState<'' | 'ok' | 'fail'>('')
  const [pacote, setPacote] = useState(false)
  return (
    <Bloco nome="Levar para um agente">
      <Button className="team-side-project" disabled>{projetarTexto(s, nomeDe)}</Button>
      <Button onClick={async () => setCopia((await copyText(s.markdown)) ? 'ok' : 'fail')}>
        {copia === 'ok' ? 'Markdown copiado' : 'Copiar como markdown'}
      </Button>
      {copia === 'fail' && <span role="status" className="team-note team-note-warn">Não foi possível copiar; abra o pacote de retomada e copie de lá.</span>}
      <Button onClick={() => setPacote(true)}>Ver pacote de retomada</Button>
      <p className="team-note">{NOTA_MARKDOWN}</p>
      {pacote && (
        <Dialogo titulo="Pacote de retomada" ocupado={false} onFechar={() => setPacote(false)} largo>
          <textarea aria-label="Pacote de retomada" readOnly className="team-input team-mono team-package" value={s.package} />
          <div className="team-dialog-foot">
            <Button onClick={() => setPacote(false)}>Fechar</Button>
          </div>
        </Dialogo>
      )}
    </Bloco>
  )
}

function Custo({ c }: { c: CostView }) {
  if (c.cost_restricted || c.cost_usd == null) return <span className="team-note">{CUSTO_RESTRITO}</span>
  return <span>{usd(c.cost_usd)}{c.partial && parcial('parte do custo não é compartilhada')}</span>
}

// Esforço até agora: custo do item (M5), tempo em sessão (M9) e tokens, que seguem o custo (D52).
function Esforco({ e }: { e: Effort }) {
  return (
    <Bloco nome="Esforço até agora">
      <div className="team-effort-row"><span className="team-note">Custo de IA</span><Custo c={e.cost} /></div>
      <div className="team-effort-row">
        <span className="team-note">Tempo em sessão</span>
        <span>{duration(e.duration_s)}</span>
        {e.active_s != null && (
          <span className="team-note">{`agente trabalhando ${duration(e.active_s)} · parado esperando o dev ${duration(Math.max(0, e.duration_s - e.active_s))}`}</span>
        )}
      </div>
      <div className="team-effort-row">
        <span className="team-note">Tokens</span>
        {e.tokens_restricted ? <span className="team-note">{CUSTO_RESTRITO}</span>
          : e.tokens == null ? <span className="team-note">não compartilhados</span>
            : <span>{e.tokens.toLocaleString('pt-BR')}{e.tokens_partial && parcial('parte dos tokens não é compartilhada')}</span>}
      </div>
    </Bloco>
  )
}

// Coluna lateral da história (Tela 3): cards de implementação, levar para um agente,
// esforço e o que produto vê.
export function Side({ s, membros, now = new Date() }: { s: StoryView; membros: Member[]; now?: Date }) {
  const nomeDe = (id: number) => membros.find((m) => m.id === id)?.name ?? `membro ${id}`
  return (
    <>
      <Bloco nome="Cards de implementação">
        {s.impl.length === 0 ? <p className="team-note">Nenhum card de implementação ainda.</p> : (
          <ul className="team-impl-list">
            {s.impl.map((c) => <CardImpl key={c.id} c={c} proprio={c.id === s.item.id} nomeDe={nomeDe} now={now} />)}
          </ul>
        )}
      </Bloco>
      <Levar s={s} nomeDe={nomeDe} />
      <Esforco e={s.effort} />
      <Bloco nome="O que produto vê">
        <p className="team-note">{PRODUTO_VE}</p>
      </Bloco>
    </>
  )
}
