import { useState, type CSSProperties, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { copyText } from '../clipboard'
import { ago } from '../signal'
import type { CostView, Effort, ImplView, Member, StoryView } from '../types'
import { CUSTO_RESTRITO, agente, btn, duration, input, panel, ultimoAgente, usd } from '../ui'
import { Dialogo } from './Actions'

const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }
const titulo: CSSProperties = { margin: 0, fontSize: 13, textTransform: 'uppercase', letterSpacing: '0.04em', color: 'var(--text-2)' }
const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const parcial = (dica: string) => <span title={dica} style={{ ...sub, marginLeft: 6 }}>parcial</span>

export const NOTA_MARKDOWN = 'O markdown leva história, critérios, decisões e perguntas abertas. Cole no ChatGPT, Gemini ou qualquer assistente.'
export const PRODUTO_VE = 'Sobe para o servidor do time: título, onde parei, plano, decisões, perguntas e custo. Prompts, transcript, comandos e código ficam na máquina do dev.'

function Bloco({ nome, children }: { nome: string; children: ReactNode }) {
  return (
    <section aria-label={nome} style={{ ...panel, gap: 8 }}>
      <h2 style={titulo}>{nome}</h2>
      {children}
    </section>
  )
}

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
    <div aria-hidden="true" style={{ display: 'flex', gap: 2, height: 6 }}>
      {tarefas.map((t, i) => {
        const feita = t.status === 'concluida'
        return <span key={i} data-testid="parte-plano" data-feita={String(feita)}
          style={{ flex: 1, borderRadius: 2, background: feita ? 'var(--ok)' : 'var(--border)' }} />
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
    <li style={{ listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 4, paddingBottom: 8, borderBottom: '1px solid var(--border)' }}>
      <div style={{ display: 'flex', gap: 8, alignItems: 'baseline' }}>
        {/* O item que é o próprio card (P2) já é esta página: a chave fica como texto. */}
        {proprio
          ? <span title={c.key} className="mono">{c.local_key || c.key}</span>
          : <Link to={`/card/${encodeURIComponent(c.key)}`} title={c.key} className="mono" style={{ color: 'var(--text)' }}>{c.local_key || c.key}</Link>}
        <span style={{ ...sub, marginLeft: 'auto' }}>{estadoTexto(c, now)}</span>
      </div>
      <span style={{ fontSize: 14 }}>{c.title.value}</span>
      {c.dev.where_stopped.trim() && <span style={sub}>{`Onde parei: ${c.dev.where_stopped}`}</span>}
      {c.plan && c.plan.total > 0 && (
        <>
          <span style={sub}>{`Plano · ${c.plan.done} de ${c.plan.total} tarefas`}</span>
          <BarraPlano c={c} />
        </>
      )}
      <span style={{ ...sub, color: ag?.cor ?? 'var(--text-2)' }}>{linha}</span>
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
      <button type="button" style={{ ...btn, textAlign: 'left', padding: '6px 12px' }} disabled>{projetarTexto(s, nomeDe)}</button>
      <button type="button" style={btn} onClick={async () => setCopia((await copyText(s.markdown)) ? 'ok' : 'fail')}>
        {copia === 'ok' ? 'Markdown copiado' : 'Copiar como markdown'}
      </button>
      {copia === 'fail' && <span role="status" style={{ ...sub, color: 'var(--warn)' }}>Não foi possível copiar; abra o pacote de retomada e copie de lá.</span>}
      <button type="button" style={btn} onClick={() => setPacote(true)}>Ver pacote de retomada</button>
      <p style={{ ...sub, margin: 0 }}>{NOTA_MARKDOWN}</p>
      {pacote && (
        <Dialogo titulo="Pacote de retomada" ocupado={false} onFechar={() => setPacote(false)}>
          <textarea aria-label="Pacote de retomada" readOnly className="mono" value={s.package}
            style={{ ...input, minHeight: 320, fontSize: 12, resize: 'vertical' }} />
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <button type="button" style={btn} onClick={() => setPacote(false)}>Fechar</button>
          </div>
        </Dialogo>
      )}
    </Bloco>
  )
}

function Custo({ c }: { c: CostView }) {
  if (c.cost_restricted || c.cost_usd == null) return <span style={sub}>{CUSTO_RESTRITO}</span>
  return <span>{usd(c.cost_usd)}{c.partial && parcial('parte do custo não é compartilhada')}</span>
}

// Esforço até agora: custo do item (M5), tempo em sessão (M9) e tokens, que seguem o custo (D52).
function Esforco({ e }: { e: Effort }) {
  const linha: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 2 }
  return (
    <Bloco nome="Esforço até agora">
      <div style={linha}><span style={sub}>Custo de IA</span><Custo c={e.cost} /></div>
      <div style={linha}>
        <span style={sub}>Tempo em sessão</span>
        <span>{duration(e.duration_s)}</span>
        {e.active_s != null && (
          <span style={sub}>{`agente trabalhando ${duration(e.active_s)} · parado esperando o dev ${duration(Math.max(0, e.duration_s - e.active_s))}`}</span>
        )}
      </div>
      <div style={linha}>
        <span style={sub}>Tokens</span>
        {e.tokens_restricted ? <span style={sub}>{CUSTO_RESTRITO}</span>
          : e.tokens == null ? <span style={sub}>não compartilhados</span>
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
        {s.impl.length === 0 ? <p style={{ ...sub, margin: 0 }}>Nenhum card de implementação ainda.</p> : (
          <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
            {s.impl.map((c) => <CardImpl key={c.id} c={c} proprio={c.id === s.item.id} nomeDe={nomeDe} now={now} />)}
          </ul>
        )}
      </Bloco>
      <Levar s={s} nomeDe={nomeDe} />
      <Esforco e={s.effort} />
      <Bloco nome="O que produto vê">
        <p style={{ margin: 0, fontSize: 13 }}>{PRODUTO_VE}</p>
      </Bloco>
    </>
  )
}
