import { useState, type CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { errText } from '../api'
import { useMe, useMembers, useSettings, useSprintBoard } from '../queries'
import { MESES, signalText, staleText } from '../signal'
import type { CostView, Member, ProductState, SprintBoard, SprintBoardItem } from '../types'
import { CORES, CUSTO_RESTRITO, ErrorLine, btn, btnPrimary, panel, pode, TYPE_ICON, TYPE_LABEL, usdCurto } from '../ui'
import { CloseSprintDialog } from './CloseSprintDialog'

const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }
const linkBtn: CSSProperties = { display: 'inline-flex', alignItems: 'center', textDecoration: 'none' }
const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const num = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 2 })

const COLUNAS: { id: ProductState; label: string; dot: string; dica: string }[] = [
  { id: 'a_fazer', label: 'A fazer', dot: 'var(--text-2)', dica: 'Atribuída; o dev ainda não clicou em Projetar' },
  { id: 'em_andamento', label: 'Em andamento', dot: 'var(--claude)', dica: 'Uma sessão de agente trabalha no card ligado' },
  { id: 'revisao', label: 'Revisão', dot: 'var(--review)', dica: 'O agente declarou pronto; falta aceite' },
  { id: 'concluido', label: 'Concluído', dot: 'var(--ok)', dica: 'Aceito por produto' },
]
const TOM_SINAL: Record<string, string> = { verde: 'var(--ok)', amarela: 'var(--warn)', cinza: 'var(--text-2)' }

function agente(a: string): { nome: string; cor: string } | null {
  const s = a.toLowerCase()
  if (!s) return null
  if (s.includes('claude')) return { nome: 'Claude Code', cor: 'var(--claude)' }
  if (s.includes('codex')) return { nome: 'Codex', cor: 'var(--codex)' }
  if (s.includes('kiro')) return { nome: 'Kiro', cor: 'var(--kiro)' }
  return { nome: a, cor: 'var(--text-2)' }
}

// "19 nov" de uma data AAAA-MM-DD, sem passar por fuso.
function dataCurta(ymd?: string) {
  const [, m, d] = (ymd ?? '').split('-').map(Number)
  return m >= 1 && m <= 12 && d ? `${d} ${MESES[m - 1]}` : ''
}

function linhaDias(b: SprintBoard) {
  if (b.days_kind === 'ultimo_dia') return 'último dia'
  if (b.days_kind === 'passou') return b.days > 0 ? `passou do fim há ${plural(b.days, 'dia útil', 'dias úteis')}` : 'passou do fim'
  return b.days === 1 ? 'falta 1 dia útil' : `faltam ${b.days} dias úteis`
}

// Custo já filtrado pelo servidor: restrito não mostra valor; parcial ganha a marca.
function Custo({ c }: { c: CostView }) {
  if (c.cost_restricted || c.cost_usd == null) return null
  return (
    <span>
      {usdCurto(c.cost_usd)}
      {c.partial && <span title="parte do custo não é compartilhada" style={{ ...sub, marginLeft: 4 }}>parcial</span>}
    </span>
  )
}

function Barra({ partes }: { partes: { valor: number; cor: string; testid?: string }[] }) {
  return (
    <div aria-hidden="true" style={{ display: 'flex', height: 6, borderRadius: 3, overflow: 'hidden', background: 'var(--border)' }}>
      {partes.map((p, i) => <div key={i} data-testid={p.testid} style={{ width: `${Math.max(0, Math.min(100, p.valor))}%`, background: p.cor }} />)}
    </div>
  )
}

function Resumo({ b }: { b: SprintBoard }) {
  const s = b.summary
  const pct = (v: number) => (s.scope_points > 0 ? (v / s.scope_points) * 100 : 0)
  const custo = s.cost.cost_usd
  const orc = s.budget_usd
  const acima = custo != null && orc != null && custo > orc
  const at = b.attention
  const bloco: CSSProperties = { ...panel, gap: 6, flex: '1 1 200px', minWidth: 0 }
  const titulo: CSSProperties = { ...sub, textTransform: 'uppercase', letterSpacing: '0.04em' }
  return (
    <section aria-label="Resumo do sprint" style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
      <div style={bloco}>
        <span style={titulo}>Meta do sprint</span>
        <span>{b.sprint.goal || 'Sem meta.'}</span>
      </div>
      <div style={bloco}>
        <span style={titulo}>Pontos concluídos</span>
        <span>{`${num(s.accepted_points)} de ${num(s.scope_points)} · ${num(s.review_points)} em revisão`}</span>
        <Barra partes={[
          { valor: pct(s.accepted_points), cor: 'var(--ok)' },
          { valor: pct(s.review_points), cor: 'var(--review)' },
        ]} />
        {s.unestimated > 0 && <span style={{ ...sub, color: 'var(--warn)' }}>{s.unestimated} sem estimativa</span>}
      </div>
      <div style={bloco}>
        <span style={titulo}>Custo de IA no sprint</span>
        {s.cost.cost_restricted || custo == null ? <span style={sub}>{CUSTO_RESTRITO}</span> : (
          <span>
            {orc != null ? `${usdCurto(custo)} de ${num(orc)}` : usdCurto(custo)}
            {s.cost.partial && <span title="parte do custo não é compartilhada" style={{ ...sub, marginLeft: 6 }}>parcial</span>}
          </span>
        )}
        {custo != null && orc != null && orc > 0 && (
          <Barra partes={[{ valor: (custo / orc) * 100, cor: acima ? 'var(--warn)' : 'var(--claude)', testid: 'barra-custo' }]} />
        )}
        {acima && <span style={{ ...sub, color: 'var(--warn)' }}>acima do orçamento</span>}
        {s.unshared_sessions > 0 && <span style={sub}>{plural(s.unshared_sessions, 'sessão sem custo compartilhado', 'sessões sem custo compartilhado')}</span>}
      </div>
      <div style={bloco}>
        <span style={titulo}>Precisa de atenção</span>
        {at.product_questions === 0 && at.stale_cards === 0 && <span style={sub}>nada esperando produto</span>}
        {at.product_questions > 0 && (
          <span style={{ color: 'var(--warn)' }}>{plural(at.product_questions, 'pergunta do agente esperando produto', 'perguntas do agente esperando produto')}</span>
        )}
        {at.stale_cards > 0 && (
          <span style={{ color: 'var(--warn)' }}>
            {`${plural(at.stale_cards, 'card sem notícia', 'cards sem notícia')}${at.stale_max_s != null ? ` ${staleText(at.stale_max_s)}` : ''}`}
          </span>
        )}
      </div>
    </section>
  )
}

function Cartao({ i, membros, now, tz }: { i: SprintBoardItem; membros: Member[]; now: Date; tz?: string }) {
  const dono = i.assignee_id == null ? undefined : membros.find((m) => m.id === i.assignee_id)
  const nomeDono = i.assignee_id == null ? '' : dono?.name ?? `membro ${i.assignee_id}`
  const ag = agente(i.agent)
  const corEpico = CORES.find((c) => c.nome === i.epic_color)?.tom ?? 'var(--text-2)'
  return (
    <Link to={`/historia/${i.key}`} aria-label={`${i.key} ${i.title}`} className="team-sprint-card"
      style={{ borderColor: i.product_questions > 0 ? 'var(--warn)' : undefined }}>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center', ...sub }}>
        <span><span aria-hidden="true">{TYPE_ICON[i.type]}</span> {TYPE_LABEL[i.type]}</span>
        <span className="mono">{i.key}</span>
        <span style={{ marginLeft: 'auto' }}>{i.points == null ? '?' : `${num(i.points)} pts`}</span>
      </div>
      <span style={{ fontSize: 14.5, fontWeight: 500, lineHeight: 1.35 }}>{i.title}</span>
      {i.epic_key && <span style={{ fontSize: 12, color: corEpico }}>{i.epic_title}</span>}
      {i.product_questions > 0 && (
        <span style={{ fontSize: 12, color: 'var(--warn)' }}><span aria-hidden="true">?</span> Agente perguntou: falta resposta de produto</span>
      )}
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 10px', alignItems: 'center', ...sub }}>
        <span>
          <span aria-hidden="true" className="team-sprint-inicial">{dono ? dono.name.charAt(0).toUpperCase() : nomeDono ? nomeDono.charAt(0).toUpperCase() : '–'}</span>
          {' '}{nomeDono || 'sem responsável'}
        </span>
        {ag && <span style={{ color: ag.cor }}>{ag.nome}</span>}
        {(i.cost.cost_usd ?? 0) > 0 || i.cost.partial ? <span style={{ marginLeft: 'auto' }}><Custo c={i.cost} /></span> : null}
      </div>
      <span style={{ fontSize: 12, display: 'flex', gap: 6, alignItems: 'center' }}>
        <span aria-hidden="true" className="team-dot" style={{ background: TOM_SINAL[i.signal.dot] ?? 'var(--text-2)' }} />
        <span>{signalText(i.signal, membros, now, tz)}</span>
      </span>
    </Link>
  )
}

export function Sprint() {
  const me = useMe()
  const membros = useMembers()
  const settings = useSettings()
  const q = useSprintBoard()
  const [resp, setResp] = useState<number | null>(null)
  const [soPergunta, setSoPergunta] = useState(false)
  const [encerrando, setEncerrando] = useState(false)

  if (q.isPending) return <p className="placeholder">Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  const b = q.data.board
  if (!b) {
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <span style={sub}>Produto / Sprint ativo</span>
        <h1 style={{ margin: 0, fontSize: 22 }}>Nenhum sprint ativo</h1>
        {q.data.planned != null && <p style={{ margin: 0 }}>Sprint {q.data.planned} está pronto para começar</p>}
        <Link to="/backlog">Ir para o Backlog</Link>
      </div>
    )
  }

  const lista = membros.data ?? []
  const nomeDe = (id: number) => lista.find((m) => m.id === id)?.name ?? `membro ${id}`
  const now = new Date()
  const tz = settings.data?.timezone
  const nomeSprint = b.sprint.name || `Sprint ${b.sprint.number}`
  const sm = b.sprint.scrum_master_id == null ? '' : nomeDe(b.sprint.scrum_master_id)
  const datas = [dataCurta(b.sprint.start_date), dataCurta(b.sprint.end_date)].filter(Boolean).join(' – ')
  const linha = [datas, linhaDias(b), sm && `Scrum Master: ${sm}`].filter(Boolean).join(' · ')

  const responsaveis = [...new Set(b.items.map((i) => i.assignee_id).filter((id): id is number => id != null))]
    .sort((x, y) => nomeDe(x).localeCompare(nomeDe(y), 'pt-BR'))
  const filtrando = resp != null || soPergunta
  const visiveis = b.items.filter((i) => (resp == null || i.assignee_id === resp) && (!soPergunta || i.product_questions > 0))
  const chip = (ativo: boolean): CSSProperties => ({ ...btn, minHeight: 30, borderRadius: 15, background: ativo ? '#2a4a82' : btn.background })
  const podeCriar = pode(me.data, 'editar_backlog')

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <header style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
        <span style={sub}>Produto / Sprint ativo</span>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
          <h1 style={{ margin: 0, fontSize: 22 }}>{`${nomeSprint} · ${b.team_name}`}</h1>
          <span style={{ marginLeft: 'auto', display: 'flex', gap: 8 }}>
            {podeCriar && <Link to="/novo" style={{ ...btn, ...linkBtn }}>Colar markdown</Link>}
            {pode(me.data, 'encerrar_sprint') && <button type="button" style={btn} onClick={() => setEncerrando(true)}>Encerrar sprint</button>}
            {podeCriar && <Link to="/novo" style={{ ...btnPrimary, ...linkBtn }}>Nova história</Link>}
          </span>
        </div>
        <span style={sub}>{linha}</span>
      </header>

      <Resumo b={b} />

      <div role="toolbar" aria-label="Filtros" style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
        <span style={{ ...sub, marginRight: 4 }}>Responsável</span>
        <button type="button" style={chip(resp == null)} aria-pressed={resp == null} onClick={() => setResp(null)}>Todos</button>
        {responsaveis.map((id) => (
          <button key={id} type="button" style={chip(resp === id)} aria-pressed={resp === id} onClick={() => setResp(id)}>{nomeDe(id)}</button>
        ))}
        <button type="button" style={{ ...chip(soPergunta), marginLeft: 12 }} aria-pressed={soPergunta} onClick={() => setSoPergunta(!soPergunta)}>
          Só com pergunta para produto
        </button>
      </div>

      <div className="team-sprint-cols">
        {COLUNAS.map((col) => {
          const itens = visiveis.filter((i) => i.state === col.id)
          const pontos = itens.reduce((s, i) => s + (i.points ?? 0), 0)
          return (
            <section key={col.id} aria-label={col.label} style={{ display: 'flex', flexDirection: 'column', gap: 10, minWidth: 0 }}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                <h2 style={{ margin: 0, fontSize: 13, display: 'flex', alignItems: 'center', gap: 8 }}>
                  <span aria-hidden="true" className="team-dot" style={{ background: col.dot }} />
                  {col.label}
                  <span style={{ ...sub, fontWeight: 400 }}>{`${itens.length} · ${num(pontos)} pts`}</span>
                </h2>
                <span style={sub}>{col.dica}</span>
              </div>
              {itens.map((i) => <Cartao key={i.key} i={i} membros={lista} now={now} tz={tz} />)}
              {itens.length === 0 && (
                <p style={{ ...sub, margin: 0 }}>{filtrando ? 'Nenhuma história com esse filtro.' : 'Nenhuma história.'}</p>
              )}
            </section>
          )
        })}
      </div>

      {encerrando && <CloseSprintDialog sprint={b.sprint} items={b.items} onClose={() => setEncerrando(false)} />}
    </div>
  )
}
