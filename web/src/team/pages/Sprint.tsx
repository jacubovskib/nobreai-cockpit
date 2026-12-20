import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { errText } from '../api'
import { IconAlert, IconBacklog, IconColumns, IconList, IconPlus, IconQuestion } from '../icons'
import { useMe, useMembers, useSettings, useSprintBoard } from '../queries'
import { MESES, signalText, staleText } from '../signal'
import { corDoEpico } from '../story/Header'
import type { CostView, Member, ProductState, SprintBoard, SprintBoardItem } from '../types'
import {
  Avatar, Badge, Button, CUSTO_RESTRITO, EmptyState, ErrorLine, Progress, TYPE_ICON, TYPE_LABEL, agente, buttonClass, pode, usdCurto, type Tone,
} from '../ui'
import { CloseSprintDialog } from './CloseSprintDialog'
import { StoryDrawer } from './StoryDrawer'
import '../styles/sprint.css'

const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const num = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 2 })

const COLUNAS: { id: ProductState; label: string; tom: Tone; dica: string }[] = [
  { id: 'a_fazer', label: 'A fazer', tom: 'neutral', dica: 'Atribuída; o dev ainda não clicou em Projetar' },
  { id: 'em_andamento', label: 'Em andamento', tom: 'brand', dica: 'Uma sessão de agente trabalha no card ligado' },
  { id: 'revisao', label: 'Revisão', tom: 'review', dica: 'O agente declarou pronto; falta aceite' },
  { id: 'concluido', label: 'Concluído', tom: 'ok', dica: 'Aceito por produto' },
]
const SINAL: Record<string, string> = { verde: 'team-dot team-dot-ok', amarela: 'team-dot team-dot-warn', cinza: 'team-dot' }
const SEM_EPICO = '-'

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
    <span className="team-mono">
      {usdCurto(c.cost_usd)}
      {c.partial && <span title="parte do custo não é compartilhada" className="team-sprint-partial">parcial</span>}
    </span>
  )
}
const temCusto = (c: CostView) => (c.cost_usd ?? 0) > 0 || !!c.partial

function Resumo({ b }: { b: SprintBoard }) {
  const s = b.summary
  const pct = (v: number) => (s.scope_points > 0 ? Math.max(0, Math.min(100, (v / s.scope_points) * 100)) : 0)
  const custo = s.cost.cost_usd
  const orc = s.budget_usd
  const acima = custo != null && orc != null && custo > orc
  const at = b.attention
  return (
    <section aria-label="Resumo do sprint" className="team-sprint-summary">
      <div className="team-sprint-cell">
        <span className="team-eyebrow">Meta do sprint</span>
        <span className="team-sprint-goal">{b.sprint.goal || 'Sem meta.'}</span>
      </div>
      <div className="team-sprint-cell">
        <span className="team-eyebrow">Pontos concluídos</span>
        <span className="team-sprint-figure">
          <strong className="team-num">{`${num(s.accepted_points)} de ${num(s.scope_points)}`}</strong>
          {' · '}<span className="team-sprint-review">{`${num(s.review_points)} em revisão`}</span>
        </span>
        {/* Dois trechos na mesma barra (aceito e em revisão); a largura é dado. */}
        <div aria-hidden="true" className="team-progress">
          <div className="team-sprint-bar">
            <div className="team-sprint-bar-ok" style={{ width: `${pct(s.accepted_points)}%` }} />
            <div className="team-sprint-bar-review" style={{ width: `${pct(s.review_points)}%` }} />
          </div>
        </div>
        {s.unestimated > 0 && <Badge tone="warn" className="team-self-start">{s.unestimated} sem estimativa</Badge>}
      </div>
      <div className="team-sprint-cell">
        <span className="team-eyebrow">Custo de IA no sprint</span>
        {s.cost.cost_restricted || custo == null ? <span className="team-sprint-hint">{CUSTO_RESTRITO}</span> : (
          <span className="team-sprint-figure">
            <strong className="team-num">{usdCurto(custo)}</strong>
            {orc != null && <>{' '}<span className="team-muted">{`de ${num(orc)}`}</span></>}
            {s.cost.partial && <span title="parte do custo não é compartilhada" className="team-sprint-partial">parcial</span>}
          </span>
        )}
        {custo != null && orc != null && orc > 0 && (
          <Progress label="Custo de IA contra o orçamento" value={custo} max={orc} tone={acima ? 'warn' : 'brand'} />
        )}
        {acima && <Badge tone="warn" className="team-self-start">acima do orçamento</Badge>}
        {s.unshared_sessions > 0 && <span className="team-sprint-hint">{plural(s.unshared_sessions, 'sessão sem custo compartilhado', 'sessões sem custo compartilhado')}</span>}
      </div>
      <div className="team-sprint-cell">
        <span className="team-eyebrow">Precisa de atenção</span>
        {at.product_questions === 0 && at.stale_cards === 0 && <span className="team-sprint-hint">nada esperando produto</span>}
        {at.product_questions > 0 && (
          <span className="team-sprint-warn"><IconQuestion size={14} />{plural(at.product_questions, 'pergunta do agente esperando produto', 'perguntas do agente esperando produto')}</span>
        )}
        {at.stale_cards > 0 && (
          <span className="team-sprint-warn">
            <IconAlert size={14} />
            {`${plural(at.stale_cards, 'card sem notícia', 'cards sem notícia')}${at.stale_max_s != null ? ` ${staleText(at.stale_max_s)}` : ''}`}
          </span>
        )}
      </div>
    </section>
  )
}

type Contexto = { membros: Member[]; now: Date; tz?: string; abrir: (key: string) => string }

function nomeDoDono(i: SprintBoardItem, membros: Member[]) {
  const dono = i.assignee_id == null ? undefined : membros.find((m) => m.id === i.assignee_id)
  return i.assignee_id == null ? '' : dono?.name ?? `membro ${i.assignee_id}`
}

function Responsavel({ i, membros }: { i: SprintBoardItem; membros: Member[] }) {
  const nome = nomeDoDono(i, membros)
  return (
    <span className="team-sprint-owner">
      {i.assignee_id != null && <Avatar id={i.assignee_id} name={nome} size="xs" />}
      <span>{nome || 'sem responsável'}</span>
    </span>
  )
}

// A cor do agente é dado: entra em linha.
function Agente({ nome }: { nome: string }) {
  const ag = agente(nome)
  return ag ? <span className="team-sprint-agent" style={{ color: ag.cor }}>{ag.nome}</span> : null
}

// Cartão do quadro: um link de verdade para a gaveta (?historia=KEY). Sem aria-label:
// o nome acessível é o conteúdo inteiro, com sinal e aviso de pergunta.
function Cartao({ i, ctx }: { i: SprintBoardItem; ctx: Contexto }) {
  // Os espaços entre os blocos não aparecem (o cartão é flex); separam as palavras no nome acessível.
  return (
    <Link to={ctx.abrir(i.key)} className={i.product_questions > 0 ? 'team-scard team-scard-question' : 'team-scard'}>
      <div className="team-scard-top">
        <span><span aria-hidden="true">{TYPE_ICON[i.type]}</span> {TYPE_LABEL[i.type]}</span>{' '}
        <span className="team-mono team-scard-key">{i.key}</span>{' '}
        <Badge className="team-num team-scard-points">{i.points == null ? '?' : `${num(i.points)} pts`}</Badge>
      </div>{' '}
      <span className="team-scard-title">{i.title}</span>{' '}
      {i.epic_key && <><span className="team-epic team-scard-epic"><span aria-hidden="true" className="team-epic-dot" style={corDoEpico(i.epic_color)} />{i.epic_title}</span>{' '}</>}
      {i.product_questions > 0 && (
        <><span className="team-scard-alert"><span aria-hidden="true">?</span> Agente perguntou: falta resposta de produto</span>{' '}</>
      )}
      <div className="team-scard-foot">
        <Responsavel i={i} membros={ctx.membros} />{' '}
        <Agente nome={i.agent} />{' '}
        {temCusto(i.cost) && <span className="team-scard-cost"><Custo c={i.cost} /></span>}
      </div>{' '}
      <span className="team-scard-signal">
        <span aria-hidden="true" className={SINAL[i.signal.dot] ?? 'team-dot'} />
        <span>{signalText(i.signal, ctx.membros, ctx.now, ctx.tz)}</span>
      </span>
    </Link>
  )
}

// Modo lista: os mesmos itens numa tabela; a chave e o título abrem a gaveta.
function Lista({ itens, ctx, filtrando }: { itens: SprintBoardItem[]; ctx: Contexto; filtrando: boolean }) {
  if (itens.length === 0) {
    return <EmptyState icon={<IconList size={18} />} title={filtrando ? 'Nenhuma história com esse filtro.' : 'Nenhuma história.'} />
  }
  return (
    <div className="team-sprint-table-wrap">
      <table className="team-sprint-table" aria-label="Histórias do sprint">
        <thead>
          <tr><th>História</th><th>Estado</th><th>Épico</th><th>Responsável</th><th>Agente</th><th>Pontos</th><th>Custo de IA</th><th>Sinal</th></tr>
        </thead>
        <tbody>
          {itens.map((i) => {
            const col = COLUNAS.find((c) => c.id === i.state)
            return (
              <tr key={i.key}>
                <td>
                  <div className="team-sprint-rowmain">
                  <Link to={ctx.abrir(i.key)} className="team-sprint-rowlink">
                    <span className="team-mono team-scard-key">{i.key}</span>{' '}
                    <strong>{i.title}</strong>
                  </Link>
                  <span className="team-sprint-rowtype"><span aria-hidden="true">{TYPE_ICON[i.type]}</span> {TYPE_LABEL[i.type]}</span>
                  {i.product_questions > 0 && <Badge tone="warn">pergunta para produto</Badge>}
                  </div>
                </td>
                <td><Badge tone={col?.tom}>{col?.label ?? i.state}</Badge></td>
                <td>{i.epic_key ? <span className="team-epic"><span aria-hidden="true" className="team-epic-dot" style={corDoEpico(i.epic_color)} />{i.epic_title}</span> : <span className="team-faint">–</span>}</td>
                <td><Responsavel i={i} membros={ctx.membros} /></td>
                <td>{agente(i.agent) ? <Agente nome={i.agent} /> : <span className="team-faint">–</span>}</td>
                <td className="team-num">{i.points == null ? '?' : `${num(i.points)} pts`}</td>
                <td>{temCusto(i.cost) ? <Custo c={i.cost} /> : <span className="team-faint">–</span>}</td>
                <td>
                  <span className="team-scard-signal">
                    <span aria-hidden="true" className={SINAL[i.signal.dot] ?? 'team-dot'} />
                    <span>{signalText(i.signal, ctx.membros, ctx.now, ctx.tz)}</span>
                  </span>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export function Sprint() {
  const me = useMe()
  const membros = useMembers()
  const settings = useSettings()
  const q = useSprintBoard()
  const [params, setParams] = useSearchParams()
  const [resp, setResp] = useState<number | null>(null)
  const [epico, setEpico] = useState('')
  const [soPergunta, setSoPergunta] = useState(false)
  const [modo, setModo] = useState<'quadro' | 'lista'>('quadro')
  const [encerrando, setEncerrando] = useState(false)

  if (q.isPending) return <p className="team-loading">Carregando…</p>
  // Sem dado nenhum, o erro ocupa a tela. Com dado em cache (a recarga falhou), o quadro
  // e a gaveta continuam, e o erro vira um aviso no topo.
  if (!q.data) return <ErrorLine text={errText(q.error)} />
  const aviso = q.isError ? <ErrorLine text={errText(q.error)} /> : null
  const b = q.data.board
  if (!b) {
    return (
      <div className="team-page">
        {aviso}
        <div>
          <span className="team-eyebrow">Produto / Sprint ativo</span>
          <h1 className="team-page-title">Nenhum sprint ativo</h1>
        </div>
        <EmptyState icon={<IconBacklog size={18} />} title={q.data.planned != null ? `Sprint ${q.data.planned} está pronto para começar` : 'Planeje o próximo sprint no Backlog'}
          action={<Link to="/backlog" className={buttonClass('primary')}>Ir para o Backlog</Link>} />
      </div>
    )
  }

  const lista = membros.data ?? []
  const nomeDe = (id: number) => lista.find((m) => m.id === id)?.name ?? `membro ${id}`
  const nomeSprint = b.sprint.name || `Sprint ${b.sprint.number}`
  const sm = b.sprint.scrum_master_id == null ? '' : nomeDe(b.sprint.scrum_master_id)
  const datas = [dataCurta(b.sprint.start_date), dataCurta(b.sprint.end_date)].filter(Boolean).join(' – ')
  const linha = [datas, linhaDias(b), sm && `Scrum Master: ${sm}`].filter(Boolean).join(' · ')

  const responsaveis = [...new Set(b.items.map((i) => i.assignee_id).filter((id): id is number => id != null))]
    .sort((x, y) => nomeDe(x).localeCompare(nomeDe(y), 'pt-BR'))
  // Épicos do filtro saem dos próprios itens do sprint.
  const epicos = [...new Map(b.items.filter((i) => i.epic_key).map((i) => [i.epic_key, i.epic_title || i.epic_key])).entries()]
    .sort((x, y) => x[1].localeCompare(y[1], 'pt-BR'))
  const temSemEpico = epicos.length > 0 && b.items.some((i) => !i.epic_key)
  const filtrando = resp != null || soPergunta || epico !== ''
  const visiveis = b.items.filter((i) => (resp == null || i.assignee_id === resp)
    && (epico === '' || (epico === SEM_EPICO ? !i.epic_key : i.epic_key === epico))
    && (!soPergunta || i.product_questions > 0))
  const chip = (ativo: boolean) => (ativo ? 'team-sprint-chip team-sprint-chip-on' : 'team-sprint-chip')
  const podeCriar = pode(me.data, 'editar_backlog')

  // A gaveta vive na URL: abrir acrescenta ?historia=KEY; fechar tira só esse parâmetro,
  // trocando a entrada do histórico (Voltar do navegador não reabre a história).
  const aberta = params.get('historia') ?? ''
  const abrir = (key: string) => {
    const p = new URLSearchParams(params)
    p.set('historia', key)
    return `/sprint?${p.toString()}`
  }
  const fechar = () => {
    const p = new URLSearchParams(params)
    p.delete('historia')
    setParams(p, { replace: true })
  }
  const ctx: Contexto = { membros: lista, now: new Date(), tz: settings.data?.timezone, abrir }

  return (
    <div className="team-page">
      {aviso}
      <header className="team-page-head">
        <div>
          <span className="team-eyebrow">Produto / Sprint ativo</span>
          <div className="team-sprint-titlerow">
            <h1 className="team-page-title">{`${nomeSprint} · ${b.team_name}`}</h1>
            <Badge tone="ok"><span aria-hidden="true" className="team-dot team-dot-live" />Ativo</Badge>
          </div>
          <p className="team-page-sub">{linha}</p>
        </div>
        <div className="team-actions">
          {podeCriar && <Link to="/novo" className={buttonClass()}>Colar markdown</Link>}
          {pode(me.data, 'encerrar_sprint') && <Button onClick={() => setEncerrando(true)}>Encerrar sprint</Button>}
          {podeCriar && <Link to="/novo" className={buttonClass('primary')}><IconPlus size={14} />Nova história</Link>}
        </div>
      </header>

      <Resumo b={b} />

      <div className="team-sprint-controls">
        <div role="toolbar" aria-label="Filtros" className="team-sprint-chips">
          <span className="team-eyebrow">Responsável</span>
          <button type="button" className={chip(resp == null)} aria-pressed={resp == null} onClick={() => setResp(null)}>Todos</button>
          {responsaveis.map((id) => (
            <button key={id} type="button" className={chip(resp === id)} aria-pressed={resp === id} onClick={() => setResp(id)}>{nomeDe(id)}</button>
          ))}
          <span aria-hidden="true" className="team-sprint-sep" />
          <button type="button" className={soPergunta ? 'team-sprint-chip team-sprint-chip-warn team-sprint-chip-on' : 'team-sprint-chip team-sprint-chip-warn'} aria-pressed={soPergunta}
            onClick={() => setSoPergunta(!soPergunta)}>
            Só com pergunta para produto
          </button>
        </div>
        <div className="team-sprint-right">
          {epicos.length > 0 && (
            <select aria-label="Filtrar por épico" className="team-input team-sprint-epic" value={epico} onChange={(e) => setEpico(e.target.value)}>
              <option value="">Todos os épicos</option>
              {epicos.map(([k, t]) => <option key={k} value={k}>{t}</option>)}
              {temSemEpico && <option value={SEM_EPICO}>Sem épico</option>}
            </select>
          )}
          <div role="group" aria-label="Visualização" className="team-seg">
            <button type="button" className="team-seg-btn" aria-pressed={modo === 'quadro'} onClick={() => setModo('quadro')}><IconColumns size={14} />Quadro</button>
            <button type="button" className="team-seg-btn" aria-pressed={modo === 'lista'} onClick={() => setModo('lista')}><IconList size={14} />Lista</button>
          </div>
        </div>
      </div>

      {modo === 'lista' ? <Lista itens={visiveis} ctx={ctx} filtrando={filtrando} /> : (
        <div className="team-sprint-board">
          {COLUNAS.map((col) => {
            const itens = visiveis.filter((i) => i.state === col.id)
            const pontos = itens.reduce((s, i) => s + (i.points ?? 0), 0)
            return (
              <section key={col.id} aria-label={col.label} className="team-sprint-col">
                <div className="team-sprint-colhead">
                  <h2 className="team-sprint-coltitle">
                    <span aria-hidden="true" className={`team-dot team-sprint-dot-${col.tom}`} />
                    {col.label}
                    <span className="team-sprint-colmeta team-num">{`${itens.length} · ${num(pontos)} pts`}</span>
                  </h2>
                  <span className="team-sprint-coldica">{col.dica}</span>
                </div>
                {itens.map((i) => <Cartao key={i.key} i={i} ctx={ctx} />)}
                {itens.length === 0 && (
                  <p className="team-sprint-colempty">{filtrando ? 'Nenhuma história com esse filtro.' : 'Nenhuma história.'}</p>
                )}
              </section>
            )
          })}
        </div>
      )}

      {encerrando && <CloseSprintDialog sprint={b.sprint} items={b.items} onClose={() => setEncerrando(false)} />}
      {aberta && <StoryDrawer key={aberta} storyKey={aberta} onClose={fechar} />}
    </div>
  )
}
