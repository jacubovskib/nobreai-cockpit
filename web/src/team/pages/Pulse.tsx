import { Link } from 'react-router-dom'
import { errText } from '../api'
import { IconAssistant, IconChevronRight, IconSprint } from '../icons'
import { useMe, useMembers, useSettings, useSprintBoard, useTriages } from '../queries'
import { MESES } from '../signal'
import type { SprintBoard } from '../types'
import { Badge, CUSTO_RESTRITO, EmptyState, ErrorLine, Progress, buttonClass, usdCurto } from '../ui'
import { triagensNaoVistas } from './InboxBell'
import { Fila } from './pulse/Fila'
import { useTeamCards } from './pulse/queries'
import { AgentesAoVivo, Atencao, Epicos } from './pulse/Secoes'
import '../styles/pulse.css'

const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const num = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 2 })

export const saudacao = (hora: number) => (hora < 12 ? 'Bom dia' : hora < 18 ? 'Boa tarde' : 'Boa noite')

// "19 nov" de uma data AAAA-MM-DD, sem passar por fuso.
function dataCurta(ymd?: string) {
  const [, m, d] = (ymd ?? '').split('-').map(Number)
  return m >= 1 && m <= 12 && d ? `${d} ${MESES[m - 1]}` : ''
}

// Mesmos textos de dias do Sprint ativo.
function linhaDias(b: SprintBoard) {
  if (b.days_kind === 'ultimo_dia') return 'último dia'
  if (b.days_kind === 'passou') return b.days > 0 ? `passou do fim há ${plural(b.days, 'dia útil', 'dias úteis')}` : 'passou do fim'
  return b.days === 1 ? 'falta 1 dia útil' : `faltam ${b.days} dias úteis`
}

function Indicadores({ b }: { b: SprintBoard }) {
  const s = b.summary
  const pct = s.scope_points > 0 ? Math.round((s.accepted_points / s.scope_points) * 100) : 0
  const emRevisao = b.items.filter((i) => i.state === 'revisao').length
  const custo = s.cost.cost_usd
  const orc = s.budget_usd
  const restrito = s.cost.cost_restricted || custo == null
  const acima = custo != null && orc != null && custo > orc
  const datas = [dataCurta(b.sprint.start_date), dataCurta(b.sprint.end_date)].filter(Boolean).join(' – ')
  return (
    <section aria-label="Indicadores do sprint" className="team-pulse-kpis">
      <div className="team-pulse-kpi" role="group" aria-label="Pontos aceitos">
        <div className="team-pulse-kpi-head"><span>Pontos aceitos</span><Badge tone="ok" className="team-num">{`${pct}%`}</Badge></div>
        <div className="team-pulse-kpi-val team-num">{num(s.accepted_points)} <small>{`de ${num(s.scope_points)} pts`}</small></div>
        <Progress value={s.accepted_points} max={s.scope_points} tone="ok" label="Pontos aceitos sobre o escopo" />
        <div className="team-pulse-kpi-foot">
          <span>{plural(b.items.length, 'história no sprint', 'histórias no sprint')}</span>
          {s.unestimated > 0 && <span className="team-pulse-warn">{`${s.unestimated} sem estimativa`}</span>}
        </div>
      </div>
      <div className="team-pulse-kpi" role="group" aria-label="Em revisão">
        <div className="team-pulse-kpi-head"><span>Em revisão</span></div>
        <div className="team-pulse-kpi-val team-num">{num(s.review_points)} <small>pts</small></div>
        <Progress value={s.review_points} max={s.scope_points} tone="review" label="Pontos em revisão sobre o escopo" />
        <div className="team-pulse-kpi-foot"><span>{plural(emRevisao, 'história esperando aceite', 'histórias esperando aceite')}</span></div>
      </div>
      <div className="team-pulse-kpi" role="group" aria-label="Dias do sprint">
        <div className="team-pulse-kpi-head"><span>Dias do sprint</span></div>
        {b.days_kind === 'faltam'
          ? <div className="team-pulse-kpi-val team-num">{b.days} <small>{b.days === 1 ? 'dia útil restante' : 'dias úteis restantes'}</small></div>
          : <div className={`team-pulse-kpi-val team-pulse-kpi-text${b.days_kind === 'passou' ? ' team-pulse-warn' : ''}`}>{linhaDias(b)}</div>}
        <div className="team-pulse-kpi-foot"><span>{datas || 'sem datas definidas'}</span></div>
      </div>
      <div className="team-pulse-kpi" role="group" aria-label="Custo de IA no sprint">
        <div className="team-pulse-kpi-head">
          <span>Custo de IA no sprint</span>
          {!restrito && orc != null && orc > 0 && <Badge tone={acima ? 'warn' : 'neutral'} className="team-num">{`${Math.round((custo / orc) * 100)}%`}</Badge>}
        </div>
        {restrito ? <div className="team-pulse-kpi-foot"><span>{CUSTO_RESTRITO}</span></div> : (
          <>
            <div className="team-pulse-kpi-val team-num">
              {usdCurto(custo)} {orc != null && <small>{`de ${usdCurto(orc)}`}</small>}
            </div>
            {orc != null && orc > 0 && <Progress value={custo} max={orc} tone={acima ? 'warn' : 'brand'} label="Custo de IA contra o orçamento" />}
            <div className="team-pulse-kpi-foot">
              {orc == null && <span>sem orçamento definido</span>}
              {acima && <span className="team-pulse-warn">acima do orçamento</span>}
              {s.cost.partial && <span title="parte do custo não é compartilhada">parcial</span>}
              {s.unshared_sessions > 0 && <span>{plural(s.unshared_sessions, 'sessão sem custo compartilhado', 'sessões sem custo compartilhado')}</span>}
            </div>
          </>
        )}
      </div>
    </section>
  )
}

// Pulse do time: a página inicial, com o resumo do sprint e o que espera produto.
export function Pulse() {
  const me = useMe()
  const membros = useMembers()
  const settings = useSettings()
  const sprint = useSprintBoard()
  const cards = useTeamCards()
  const triages = useTriages()

  const agora = new Date()
  const b = sprint.data?.board ?? null
  const time = b?.team_name || settings.data?.name || ''
  const lista = membros.data ?? []
  const primeiroNome = me.data?.name.trim().split(/\s+/)[0] ?? ''
  const nomeSprint = b ? b.sprint.name || `Sprint ${b.sprint.number}` : ''
  const sm = b?.sprint.scrum_master_id == null ? '' : lista.find((m) => m.id === b.sprint.scrum_master_id)?.name ?? ''
  const naoVistas = triagensNaoVistas(triages.data)
  const listaCards = cards.data ?? []
  const secoesCards = { cards: listaCards, carregando: cards.isPending, erro: cards.isError }

  return (
    <div className="team-page team-pulse">
      <header className="team-pulse-hero">
        <div className="team-pulse-hero-left">
          <div className="team-pulse-kicker">
            {b && <Badge tone="ok"><span aria-hidden="true" className="team-dot team-dot-live" />{`${nomeSprint} em andamento`}</Badge>}
            {b && <Badge>{linhaDias(b)}</Badge>}
            {sm && <Badge>{`Scrum Master: ${sm}`}</Badge>}
            {sprint.isSuccess && !b && <Badge>sem sprint ativo</Badge>}
          </div>
          <h1 className="team-page-title">{time ? `Pulse do time · ${time}` : 'Pulse do time'}</h1>
          <p className="team-page-sub">
            {`${saudacao(agora.getHours())}${primeiroNome ? `, ${primeiroNome}` : ''}.`}
            {b ? ` Meta do sprint: ${b.sprint.goal || 'sem meta.'}` : ''}
          </p>
        </div>
        <div className="team-actions">
          <Link to="/chat" className={buttonClass()}><IconAssistant size={14} />Assistente</Link>
          {b && <Link to="/sprint" className={buttonClass('primary')}><IconSprint size={14} />Abrir sprint ativo</Link>}
        </div>
      </header>

      {sprint.isPending && <p className="team-pulse-note">Carregando…</p>}
      {sprint.isError && <ErrorLine text={errText(sprint.error)} />}
      {sprint.isSuccess && !b && (
        <EmptyState icon={<IconSprint size={18} />} title="Nenhum sprint ativo"
          action={<Link to="/backlog" className={buttonClass('primary', 'sm')}>Ir para o Backlog<IconChevronRight size={12} /></Link>}>
          {sprint.data.planned != null
            ? `Sprint ${sprint.data.planned} está pronto para começar. O planejamento fica no Backlog.`
            : 'Os indicadores e a fila de produto aparecem quando um sprint começar. O planejamento fica no Backlog.'}
        </EmptyState>
      )}
      {b && <Indicadores b={b} />}

      <div className="team-pulse-grid">
        <div className="team-pulse-col">
          {b && <Fila itens={b.items} membros={lista} tz={settings.data?.timezone} now={agora} />}
          <AgentesAoVivo {...secoesCards} membros={lista} staleAfterMin={settings.data?.stale_after_min} now={agora.getTime()} />
        </div>
        <div className="team-pulse-col">
          {(b || naoVistas.length > 0) && <Atencao board={b} triagens={naoVistas} />}
          <Epicos {...secoesCards} />
        </div>
      </div>
    </div>
  )
}
