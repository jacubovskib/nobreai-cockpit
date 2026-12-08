import { useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCards, useProjects } from '../api/queries'
import { patch, post } from '../api/client'
import type { CardSummary, CardType, Column, Project } from '../api/types'
import { AgentIcon } from '../ui/AgentIcon'
import { AgentSwatch } from '../ui/AgentSwatch'
import { Credits, Money } from '../ui/Money'
import { ReadinessPips } from '../ui/ReadinessPips'
import { ProjectTag } from '../ui/ProjectTag'
import { useWithProject } from '../app/project'
import { NewTask } from './NewTask'
import { CardDrawer } from './board/CardDrawer'
import { ArchiveDialog, DeleteDialog } from './card/RemoveDialogs'
import { FilterListbox } from './board/FilterListbox'
import {
  COLUMNS, DONE_VISIBLE, PRIORITY_COLOR, PRIORITY_LABEL, TYPE_COLOR, TYPE_ICON, TYPE_LABEL,
  ageText, applyBoardFilter, boardStrip, cardMarks, epicOptions, formatDueShort, groupByColumn, groupBySwimlane,
  handoffHint, hasSession, isBareBacklog, manualLabel, matchesDueFilter, minutesSince, plural, recentDone, signalColor, signalText,
  todayISO,
  type DueFilter, type SwimlaneMode,
} from './boardModel'

const TYPES = Object.keys(TYPE_LABEL) as CardType[]

const AGENT_OPTIONS = [
  { value: 'claude', label: 'Claude Code' },
  { value: 'codex', label: 'Codex' },
  { value: 'kiro', label: 'Kiro' },
  { value: 'agy', label: 'Antigravity' },
  { value: '__none__', label: 'Sem agente' },
]

const DUE_OPTIONS: { value: DueFilter; label: string }[] = [
  { value: 'atrasado', label: 'Atrasados' },
  { value: 'hoje', label: 'Vence hoje' },
  { value: 'semana', label: 'Próximos 7 dias' },
  { value: 'com_prazo', label: 'Com prazo' },
  { value: 'sem_prazo', label: 'Sem prazo' },
]

const selectStyle: React.CSSProperties = {
  minHeight: 36, padding: '0 8px', background: 'var(--surface)', color: 'var(--text)',
  border: '1px solid #2E333E', borderRadius: 8, font: 'inherit', fontSize: 12.5,
}
const nowrap: CSSProperties = { whiteSpace: 'nowrap', flex: 'none' }
// "Onde parei" no board: no máximo 2 linhas; o texto completo fica na página do card ou drawer.
const clamp2: CSSProperties = {
  display: '-webkit-box', WebkitBoxOrient: 'vertical', WebkitLineClamp: 2, overflow: 'hidden',
  fontSize: 12, color: 'var(--text-2)', lineHeight: 1.4,
}
const action: CSSProperties = {
  display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minHeight: 30, padding: '0 10px',
  borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)',
  fontSize: 12, fontWeight: 500, textDecoration: 'none',
}
const actionPrimary: CSSProperties = { ...action, border: '1px solid #E8EAEE', background: '#E8EAEE', color: '#0E1014' }
const smallBtn: CSSProperties = {
  minHeight: 28, padding: '0 8px', borderRadius: 6, border: '1px solid #2E333E',
  background: 'var(--surface)', color: 'var(--text)', font: 'inherit', fontSize: 12, cursor: 'pointer',
}
const stripBtn: CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 6, minHeight: 34, padding: '0 12px',
  borderRadius: 8, border: '1px solid #2E333E', background: '#181B22', color: 'var(--text)',
  font: 'inherit', fontSize: 12.5, cursor: 'pointer',
}
const linkBtn: CSSProperties = {
  alignSelf: 'flex-start', minHeight: 30, padding: '0 4px', background: 'none', border: 'none',
  color: 'var(--text-2)', textDecoration: 'underline', font: 'inherit', fontSize: 12.5, cursor: 'pointer',
}
const pill: CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 5, padding: '1px 7px', borderRadius: 999,
  background: '#111318', border: '1px solid var(--border)', fontSize: 11.5, color: 'var(--text-2)',
}

const colId = (c: Column) => `board-col-${c}`

type Removal = { kind: 'archive' | 'delete'; card: CardSummary }

const cardBox = (c: CardSummary, stale: boolean): React.CSSProperties => {
  const accent = c.type && c.type !== 'tarefa' ? TYPE_COLOR[c.type] : undefined
  return {
    display: 'flex', flexDirection: 'column', gap: 7, padding: '11px 12px', borderRadius: 9, background: '#181B22',
    border: `1px solid ${stale ? '#4A3B17' : c.column === 'pausado' && !c.where_stopped ? '#4D2427' : '#262A33'}`,
    borderLeft: accent ? `3px solid ${accent}` : undefined,
    color: 'inherit',
  }
}

function InlineCreate({
  projects, defaultProjectId, onCreated,
}: {
  projects: Project[]; defaultProjectId: number | null; onCreated: () => void
}) {
  const [open, setOpen] = useState(false)
  const [title, setTitle] = useState('')
  const [type, setType] = useState<CardType>('tarefa')
  const [projectId, setProjectId] = useState<number>(defaultProjectId ?? projects[0]?.id ?? 0)
  const [error, setError] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)

  const effectiveProject = defaultProjectId ?? (projectId || projects[0]?.id || 0)

  const create = useMutation({
    mutationFn: () => post('/api/cards', { title: title.trim(), type, project_id: effectiveProject }),
    onSuccess: () => {
      setTitle('')
      setError('')
      setOpen(false)
      onCreated()
    },
    onError: (e: Error) => setError(e.message),
  })

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => {
          setOpen(true)
          setTimeout(() => inputRef.current?.focus(), 0)
        }}
        style={{
          display: 'flex', alignItems: 'center', gap: 6, width: '100%', minHeight: 34, padding: '0 10px',
          borderRadius: 8, border: '1px dashed #2E333E', background: 'transparent', color: 'var(--text-2)',
          font: 'inherit', fontSize: 12.5, cursor: 'pointer', textAlign: 'left',
        }}
      >
        + Criar
      </button>
    )
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (!title.trim() || !effectiveProject) return
        create.mutate()
      }}
      style={{
        display: 'flex', flexDirection: 'column', gap: 8, padding: 10, borderRadius: 9,
        background: '#181B22', border: '1px solid #3A3F4B',
      }}
    >
      <input
        ref={inputRef}
        aria-label="Título do novo card"
        placeholder="O que precisa ser feito?"
        value={title}
        onChange={(e) => setTitle(e.target.value)}
        onKeyDown={(e) => { if (e.key === 'Escape') { setOpen(false); setError('') } }}
        style={{ ...selectStyle, width: '100%', padding: '0 10px', background: '#0F1116' }}
      />
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
        <select aria-label="Tipo do novo card" value={type} onChange={(e) => setType(e.target.value as CardType)} style={{ ...selectStyle, minHeight: 30, fontSize: 12 }}>
          {TYPES.map((t) => <option key={t} value={t}>{TYPE_LABEL[t]}</option>)}
        </select>
        {defaultProjectId == null && projects.length > 1 && (
          <select aria-label="Projeto do novo card" value={effectiveProject} onChange={(e) => setProjectId(Number(e.target.value))} style={{ ...selectStyle, minHeight: 30, fontSize: 12, flex: 1, minWidth: 90 }}>
            {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        )}
      </div>
      {error && <span role="alert" style={{ fontSize: 12, color: 'var(--err)' }}>{error}</span>}
      <div style={{ display: 'flex', gap: 6, justifyContent: 'flex-end' }}>
        <button type="button" style={smallBtn} onClick={() => { setOpen(false); setError('') }}>Cancelar</button>
        <button type="submit" disabled={create.isPending || !title.trim() || !effectiveProject} style={{ ...actionPrimary, minHeight: 28, padding: '0 10px', cursor: 'pointer' }}>
          {create.isPending ? 'Criando…' : 'Criar'}
        </button>
      </div>
    </form>
  )
}

function BoardCard({
  card, onMove, onOpen, onRemove, busy, tag,
}: {
  card: CardSummary; onMove: (key: string, col: Column) => void; onOpen: (card: CardSummary) => void
  onRemove: (removal: Removal) => void; busy: boolean; tag?: React.ReactNode
}) {
  const withP = useWithProject()
  const signal = signalText(card)
  const isEpic = card.type === 'epico'
  // Épico em andamento não tem sessão por desenho: nunca mostra o aviso de sessão parada.
  const stale = card.column === 'em_andamento' && !card.live && !card.manual && !signal && !isEpic
  const totals = isEpic && card.tree_totals ? card.tree_totals : card.totals
  const labels = card.labels ?? []
  const mins = minutesSince(card.last_activity_at)
  const staleText = card.pid_dead_at
    ? `processo encerrado há ${minutesSince(card.pid_dead_at)} min`
    : card.last_activity_at ? `sem sessão há ${mins} min` : 'sem sessão viva'
  const [menu, setMenu] = useState(false)
  const menuBtn = useRef<HTMLButtonElement>(null)
  // Fechar o menu devolve o foco ao botão ⋯ (senão ele cairia no body).
  const closeMenu = () => { setMenu(false); menuBtn.current?.focus() }
  const cardTo = withP(`/cards/${card.key}`)
  // Backlog sem sessão: só chave, tipo e título (e o que você definiu), sem rodapé zerado.
  const bare = isBareBacklog(card)
  const hint = handoffHint(card)
  const marks = cardMarks(card, card.readiness.ready)
  const merged = !!card.branch_merged_at && card.column !== 'concluido'
  const showFooter = !bare && (isEpic || hasSession(card) || !!card.agent)
  const typeColor = card.type ? TYPE_COLOR[card.type] : 'var(--text-2)'

  const handleCardClick = (e: React.MouseEvent<HTMLElement>) => {
    const target = e.target as HTMLElement
    if (target.closest('a, button, select, input')) return
    onOpen(card)
  }

  return (
    <article
      className="board-card"
      draggable
      onClick={handleCardClick}
      onDragStart={(e) => { e.dataTransfer.setData('text/plain', card.key); e.dataTransfer.effectAllowed = 'move' }}
      onKeyDown={(e) => { if (e.key === 'Escape' && menu) closeMenu() }}
      style={cardBox(card, stale)}
      aria-label={`${card.key} ${card.title}`}
    >
      {/* Topo estilo Jira: título em destaque + menu de ações */}
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 8 }}>
        <Link
          to={cardTo}
          style={{
            fontSize: 13.5, fontWeight: 500, color: 'var(--text)', textDecoration: 'none', lineHeight: 1.35,
            display: '-webkit-box', WebkitBoxOrient: 'vertical', WebkitLineClamp: 2, overflow: 'hidden', flex: 1, minWidth: 0,
          }}
        >
          {card.title}
        </Link>
        <button
          ref={menuBtn}
          type="button"
          aria-label={`Ações de ${card.key}`}
          aria-expanded={menu}
          title="Ações do card"
          onClick={() => setMenu((v) => !v)}
          style={{ ...smallBtn, minWidth: 26, minHeight: 24, padding: 0, background: menu ? '#2A2F3A' : 'transparent', borderColor: menu ? '#4A505D' : 'transparent', color: 'var(--text-2)', fontSize: 15, lineHeight: 1, flexShrink: 0 }}
        >
          <span aria-hidden="true">⋯</span>
        </button>
      </div>

      {menu && (
        <div role="group" aria-label={`Ações de ${card.key}`} style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <button type="button" style={{ ...smallBtn, alignSelf: 'flex-start' }} onClick={() => { closeMenu(); onOpen(card) }}>Editar</button>
          <div role="group" aria-label={`Mover ${card.key} para`} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 5, fontSize: 11.5, color: 'var(--text-2)' }}>
            <span>Mover para</span>
            {COLUMNS.filter((c) => c.id !== card.column).map((c) => (
              <button key={c.id} type="button" disabled={busy} style={smallBtn} onClick={() => { closeMenu(); onMove(card.key, c.id) }}>
                {c.label}
              </button>
            ))}
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5 }}>
            <button type="button" style={smallBtn} onClick={() => { closeMenu(); onRemove({ kind: 'archive', card }) }}>Arquivar</button>
            <button type="button" style={{ ...smallBtn, color: 'var(--err)' }} onClick={() => { closeMenu(); onRemove({ kind: 'delete', card }) }}>Excluir</button>
          </div>
        </div>
      )}

      {/* Épico, projeto, pessoa, prazo e labels */}
      {(card.parent_key || tag || labels.length > 0 || card.manual || card.assignee || card.due_at) && (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 5 }}>
          {card.parent_key && (
            <Link
              to={withP(`/cards/${card.parent_key}`)}
              style={{
                fontSize: 11, fontWeight: 500, padding: '1px 7px', borderRadius: 4,
                background: 'rgba(167, 139, 250, 0.14)', border: '1px solid rgba(167, 139, 250, 0.32)',
                color: '#D8CCFF', textDecoration: 'none', maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
              }}
            >
              ◆ {card.parent_title}
            </Link>
          )}
          {tag}
          {(card.manual || card.assignee) && (
            <span className="badge" style={{ fontSize: 11, padding: '1px 7px', color: '#D0D6E2' }}>
              {card.manual ? manualLabel(card.assignee) : `@${card.assignee}`}
            </span>
          )}
          {card.due_at && (() => {
            const today = todayISO()
            const overdue = card.due_at < today && card.column !== 'concluido'
            const dueToday = card.due_at === today && card.column !== 'concluido'
            return (
              <span
                className="badge mono"
                title={`Prazo: ${card.due_at}`}
                style={{
                  fontSize: 11, padding: '1px 7px',
                  color: overdue ? 'var(--err)' : dueToday ? 'var(--warn)' : 'var(--text-2)',
                  borderColor: overdue ? '#4D2427' : dueToday ? '#4A3B17' : undefined,
                  background: overdue ? '#1F1416' : dueToday ? '#1E1A12' : undefined,
                }}
              >
                {formatDueShort(card.due_at)}
              </span>
            )
          })()}
          {labels.map((l) => <span key={l} className="badge" style={{ fontSize: 11, padding: '1px 7px' }}>{l}</span>)}
        </div>
      )}

      {/* Sinais e alertas do card */}
      {(signal || card.waiting_on_you || marks.length > 0 || merged || stale || hint) && (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '4px 6px' }}>
          {signal && (
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 11.5, color: signalColor(card.signal) }}>
              {card.signal === 'parado'
                ? <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" aria-hidden="true"><path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" /></svg>
                : <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" aria-hidden="true"><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></svg>}
              {signal}
            </span>
          )}
          {card.waiting_on_you && <span className="badge" style={{ fontSize: 11, padding: '1px 7px' }}>{card.waiting_reason ? `esperando você · ${card.waiting_reason}` : 'esperando você'}</span>}
          {marks.map((m) => <span key={m} className="badge" style={{ fontSize: 11, padding: '1px 7px' }}>{m}</span>)}
          {merged && <span className="badge" style={{ fontSize: 11, padding: '1px 7px' }}>branch integrada</span>}
          {stale && (
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 11.5, color: 'var(--warn)' }}>
              <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" aria-hidden="true"><path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" /></svg>
              {staleText}
            </span>
          )}
          {hint && (
            <span className="badge" style={{ ...nowrap, display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 11, padding: '1px 7px', color: card.readiness.ready ? 'var(--ok)' : undefined }}>
              {!card.readiness.ready && <ReadinessPips met={card.readiness.met} total={card.readiness.total} />}
              {hint}
            </span>
          )}
        </div>
      )}

      {card.where_stopped && (
        <span title={card.where_stopped} style={clamp2}>Onde parei: {card.where_stopped}</span>
      )}

      {isEpic && card.children && (
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 11.5, color: 'var(--text-2)' }}>
          <progress aria-label="Filhas concluídas" max={Math.max(card.children.total, 1)} value={card.children.done} style={{ flex: 1, height: 5 }} />
          <span className="mono">{card.children.done}/{card.children.total}</span>
        </div>
      )}

      {/* Rodapé estilo Jira: tipo + chave à esquerda; pontos, prioridade, ao vivo à direita */}
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '4px 8px', paddingTop: 4 }}>
        {card.type && card.type !== 'tarefa' && (
          <span style={{ ...nowrap, fontSize: 11.5, color: typeColor, fontWeight: 500 }}>
            <span aria-hidden="true">{TYPE_ICON[card.type]}</span> {TYPE_LABEL[card.type]}
          </span>
        )}
        <span className="mono" data-testid="card-key" title={card.team_key ? card.key : undefined} style={{ ...nowrap, fontSize: 11.5, color: 'var(--text-2)' }}>
          {card.team_key ?? card.key}
        </span>
        {card.team_key && <span className="badge" style={{ ...nowrap, fontSize: 10.5, padding: '1px 6px' }}>do time</span>}

        <span style={{ marginLeft: 'auto', display: 'inline-flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          {card.points != null && (
            <span style={{ ...pill, fontWeight: 600, color: 'var(--text)' }}>{card.points.toLocaleString('pt-BR')} pts</span>
          )}
          {card.priority && card.priority !== 'media' && (
            <span style={{ fontSize: 11.5, fontWeight: 500, color: PRIORITY_COLOR[card.priority] }}>{PRIORITY_LABEL[card.priority]}</span>
          )}
          {card.live && (
            <span style={{ ...nowrap, display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 11, color: 'var(--ok)' }}>
              <svg width="7" height="7" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="3.5" fill="var(--ok)" /></svg>
              ao vivo
            </span>
          )}
        </span>
      </div>

      {showFooter && (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '4px 10px', fontSize: 11.5, color: 'var(--text-2)', paddingTop: 6, borderTop: '1px solid var(--border)' }}>
          {card.agent && <span style={{ color: '#C3C8D2' }}><AgentSwatch agent={card.agent} /></span>}
          {card.session_count > 0 && <span>{plural(card.session_count, 'sessão', 'sessões')}</span>}
          <span style={{ marginLeft: 'auto', color: 'var(--text)', fontWeight: 500 }}>
            <Money usd={totals.cost_usd} unpriced={totals.unpriced} /><Credits credits={totals.credits} />
          </span>
        </div>
      )}

      {card.column === 'pausado' && !isEpic && (
        <Link to={`${cardTo}#cont-t`} aria-label={`Continuar ${card.key}`} style={action}>Continuar</Link>
      )}
      {card.column === 'revisao' && (
        <Link to={cardTo} aria-label={`Revisar e aprovar ${card.key}`} style={actionPrimary}>Revisar e aprovar</Link>
      )}
    </article>
  )
}

export function Board() {
  const { data, isPending, isError } = useCards()
  const qc = useQueryClient()
  const projects = useProjects().data ?? []
  const [agentsFilter, setAgentsFilter] = useState<string[]>([])
  const [assigneesFilter, setAssigneesFilter] = useState<string[]>([])
  const [projectsFilter, setProjectsFilter] = useState<string[]>([])
  const [typesFilter, setTypesFilter] = useState<string[]>([])
  const [dueFilter, setDueFilter] = useState<string[]>([])
  const [search, setSearch] = useState('')
  const [doneOpen, setDoneOpen] = useState(false)
  const [swimlaneMode, setSwimlaneMode] = useState<SwimlaneMode>('none')
  const [collapsedLanes, setCollapsedLanes] = useState<Record<string, boolean>>({})
  const [selectedKey, setSelectedKey] = useState<string | null>(null)
  // O diálogo fica fora do card: o clique nele não abre o painel, e ele segue
  // aberto quando o card sai da lista.
  const [removal, setRemoval] = useState<Removal | null>(null)
  const closeRemoval = () => setRemoval(null)
  const [params, setParams] = useSearchParams()
  const epicParam = params.get('epico') ?? ''
  const typeParam = params.get('tipo') ?? ''
  const activeTypes = typesFilter.length > 0
    ? (typesFilter as CardType[])
    : ((TYPES as string[]).includes(typeParam) ? [typeParam as CardType] : [])
  const filter = {
    epic: epicParam,
    type: '' as CardType | '',
    waiting: params.get('espera') === '1',
  } as const
  const setParam = (k: string, v: string) => setParams((prev) => {
    const q = new URLSearchParams(prev)
    if (v) q.set(k, v); else q.delete(k)
    return q
  }, { replace: true })
  const [error, setError] = useState('')
  const [over, setOver] = useState<string | null>(null)

  const move = useMutation({
    mutationFn: ({ key, column }: { key: string; column: Column }) => patch(`/api/cards/${key}`, { column }),
    onSuccess: () => { setError(''); qc.invalidateQueries({ queryKey: ['cards'] }); qc.invalidateQueries({ queryKey: ['overview'] }) },
    // Sem atualização otimista: a coluna só muda quando o servidor aceita, então
    // falhar mantém o card onde estava; mostramos o erro do servidor.
    onError: (e: Error) => setError(e.message),
  })
  const onMove = (key: string, column: Column) => {
    const cur = data?.find((c) => c.key === key)
    if (!cur || cur.column === column) return
    setError('')
    move.mutate({ key, column })
  }

  // O Board é global (como o Overview): fica fora do filtro de empresas/projetos da sidebar
  // e usa seus próprios listboxes de filtro.
  const all = data ?? []
  const selectedProjectIds = (() => {
    if (projectsFilter.length === 0) return null
    const set = new Set<number>()
    for (const raw of projectsFilter) {
      const id = Number(raw)
      if (!Number.isFinite(id)) continue
      set.add(id)
      for (const p of projects) if (p.parent_id === id) set.add(p.id)
    }
    return set
  })()
  const inProject = (c: CardSummary) => selectedProjectIds === null || (c.project_id !== null && selectedProjectIds.has(c.project_id))
  const byProject = all.filter(inProject)
  // Épico de um grupo-pai fica visível quando filtramos um sub-projeto: com filtro de épico
  // ativo ou quando alguma filha visível aponta para ele.
  const parentIds = new Set(selectedProjectIds === null ? [] : projects.filter((p) => selectedProjectIds.has(p.id) && p.parent_id != null).map((p) => p.parent_id as number))
  const visibleParents = new Set(byProject.map((c) => c.parent_key).filter(Boolean))
  const groupEpics = all.filter((c) => c.type === 'epico' && !inProject(c) && parentIds.has(c.project_id)
    && (c.key === filter.epic || visibleParents.has(c.key)))
  const scoped = [...groupEpics, ...byProject]
  const options = epicOptions(scoped, filter.epic)

  const activeDue = (dueFilter[0] ?? '') as DueFilter
  const filteredBase = scoped.filter((c) => {
    if (agentsFilter.length > 0 && c.type !== 'epico') {
      const ag = c.agent || '__none__'
      if (!agentsFilter.includes(ag)) return false
    }
    if (assigneesFilter.length > 0) {
      const person = (c.assignee ?? '').trim() || '__none__'
      if (!assigneesFilter.includes(person)) return false
    }
    if (activeTypes.length > 0 && !activeTypes.includes(c.type)) return false
    if (!matchesDueFilter(c, activeDue)) return false
    return true
  })
  const withoutWaiting = applyBoardFilter(filteredBase, { ...filter, waiting: false, search })
  const waitingCount = withoutWaiting.filter((c) => c.waiting_on_you).length
  const cards = filter.waiting ? withoutWaiting.filter((c) => c.waiting_on_you) : withoutWaiting
  const swimlanes = groupBySwimlane(cards, swimlaneMode, projects)
  const selectedCard = selectedKey ? all.find((c) => c.key === selectedKey) ?? null : null
  // A faixa conta sobre os mesmos cards que as colunas mostram.
  const strip = boardStrip(cards)
  const oldest = ageText(strip.oldestReview)
  const goTo = (col: Column) => {
    const el = document.getElementById(colId(col))
    el?.scrollIntoView?.({ behavior: 'smooth', block: 'nearest', inline: 'start' })
    el?.focus?.({ preventScroll: true })
  }
  const num: CSSProperties = { fontWeight: 600, fontVariantNumeric: 'tabular-nums' }
  const showProjectTag = selectedProjectIds === null || selectedProjectIds.size > 1
  const singleProjectId = projectsFilter.length === 1 ? Number(projectsFilter[0]) : null
  const repoProjects = projects.filter((p) => p.kind !== 'group')

  const assigneeList = [...new Set(all.map((c) => (c.assignee ?? '').trim()).filter(Boolean))].sort((a, b) => a.localeCompare(b))
  const assigneeOptions = [
    ...assigneeList.map((name) => ({ value: name, label: name })),
    { value: '__none__', label: 'Sem responsável' },
  ]
  const projectOptions = [...projects]
    .sort((a, b) => a.name.localeCompare(b.name))
    .map((p) => {
      const parent = p.parent_id != null ? projects.find((x) => x.id === p.parent_id) : null
      return { value: String(p.id), label: parent ? `${parent.name} › ${p.name}` : p.name }
    })
  const typeOptions = TYPES.map((t) => ({
    value: t,
    label: TYPE_LABEL[t],
    icon: <span aria-hidden="true" style={{ color: TYPE_COLOR[t] }}>{TYPE_ICON[t]}</span>,
  }))
  const agentOptions = AGENT_OPTIONS.map((a) => ({
    value: a.value,
    label: a.label,
    icon: a.value !== '__none__' ? <AgentIcon agent={a.value} size={13} /> : undefined,
  }))
  const hasAnyFilter = agentsFilter.length > 0 || assigneesFilter.length > 0 || projectsFilter.length > 0
    || activeTypes.length > 0 || dueFilter.length > 0 || filter.epic !== '' || filter.waiting || search.trim() !== ''
  const clearAllFilters = () => {
    setAgentsFilter([])
    setAssigneesFilter([])
    setProjectsFilter([])
    setTypesFilter([])
    setDueFilter([])
    setSearch('')
    if (filter.epic) setParam('epico', '')
    if (typeParam) setParam('tipo', '')
    if (filter.waiting) setParam('espera', '')
  }

  const renderColumns = (laneCards: CardSummary[], laneId: string, isSingleLane: boolean) => {
    const groups = groupByColumn(laneCards)
    return (
      <div style={{ overflowX: 'auto', paddingBottom: 6 }}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(236px, 1fr))', gap: 12, alignItems: 'start', minWidth: 1228 }}>
          {COLUMNS.map((col) => {
            const total = groups[col.id].length
            const shown = col.id === 'concluido' ? recentDone(groups[col.id], doneOpen ? Infinity : DONE_VISIBLE) : groups[col.id]
            const dropKey = `${laneId}:${col.id}`
            return (
              <section
                key={col.id}
                id={isSingleLane ? colId(col.id) : undefined}
                tabIndex={-1}
                aria-label={col.label}
                onDragOver={(e) => { e.preventDefault(); setOver(dropKey) }}
                onDragLeave={() => setOver((o) => (o === dropKey ? null : o))}
                onDrop={(e) => {
                  e.preventDefault()
                  setOver(null)
                  const key = e.dataTransfer.getData('text/plain')
                  if (key) onMove(key, col.id)
                }}
                style={{
                  display: 'flex', flexDirection: 'column', gap: 8, padding: 10, borderRadius: 10, background: '#121419',
                  border: `1px solid ${over === dropKey ? '#5B8AF0' : '#1F232B'}`,
                  boxShadow: over === dropKey ? 'inset 0 0 0 1px rgba(91,138,240,0.35)' : undefined,
                  minHeight: isSingleLane ? 420 : 120,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '2px 4px 4px', borderBottom: '1px solid #1C2029' }}>
                  <h2 title={col.rule} style={{ fontSize: 12.5, fontWeight: 600, display: 'flex', alignItems: 'center', gap: 7, textTransform: 'uppercase', letterSpacing: '0.04em', color: '#C3C8D2' }}>
                    <span aria-hidden="true" style={{ display: 'inline-block', width: 7, height: 7, borderRadius: '50%', background: col.dot }} />
                    {col.label}
                  </h2>
                  <span className="mono" style={pill}>{total}</span>
                </div>

                <div
                  className="scroll-list"
                  style={{
                    display: 'flex', flexDirection: 'column', gap: 8,
                    maxHeight: isSingleLane ? 'calc(100vh - 280px)' : undefined,
                    overflowY: isSingleLane ? 'auto' : undefined,
                    paddingRight: isSingleLane ? 2 : 0,
                  }}
                >
                  {shown.map((c) => (
                    <BoardCard
                      key={c.key}
                      card={c}
                      onMove={onMove}
                      onOpen={(item) => setSelectedKey(item.key)}
                      onRemove={setRemoval}
                      busy={move.isPending}
                      tag={showProjectTag ? <ProjectTag project={projects.find((p) => p.id === c.project_id) ?? null} projects={projects} /> : undefined}
                    />
                  ))}
                  {col.id === 'concluido' && total > DONE_VISIBLE && (
                    <button type="button" aria-expanded={doneOpen} style={linkBtn} onClick={() => setDoneOpen((v) => !v)}>
                      {doneOpen ? `Mostrar só os ${DONE_VISIBLE} mais recentes` : `Ver os ${total} concluídos`}
                    </button>
                  )}
                  {isSingleLane && col.id === 'backlog' && repoProjects.length > 0 && (
                    <InlineCreate
                      projects={repoProjects}
                      defaultProjectId={singleProjectId}
                      onCreated={() => {
                        qc.invalidateQueries({ queryKey: ['cards'] })
                        qc.invalidateQueries({ queryKey: ['overview'] })
                      }}
                    />
                  )}
                </div>
              </section>
            )
          })}
        </div>
      </div>
    )
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <header style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ display: 'flex', alignItems: 'baseline', gap: 10, flexWrap: 'wrap' }}>
          <h1 style={{ fontSize: 24, fontWeight: 600, letterSpacing: '-0.02em' }}>Board</h1>
          <span style={{ fontSize: 13, color: 'var(--text-2)' }}>As colunas seguem as sessões dos agentes; trabalho sem agente aparece como manual</span>
        </div>
        <NewTask />
      </header>

      {/* Barra de filtros compacta com listboxes (Agente, Pessoa, Projeto, Tipo, Prazo) */}
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
        <input
          type="search"
          aria-label="Buscar card"
          placeholder="Buscar por chave ou título"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          style={{ ...selectStyle, width: 210, padding: '0 10px' }}
        />
        <FilterListbox label="Agente" options={agentOptions} selected={agentsFilter} onChange={setAgentsFilter} />
        <FilterListbox label="Pessoa" options={assigneeOptions} selected={assigneesFilter} onChange={setAssigneesFilter} />
        <FilterListbox label="Projeto" options={projectOptions} selected={projectsFilter} onChange={setProjectsFilter} />
        <FilterListbox
          label="Tipo"
          ariaLabel="Filtrar por tipo de card"
          options={typeOptions}
          selected={activeTypes}
          onChange={(next) => {
            setTypesFilter(next)
            if (typeParam) setParam('tipo', '')
          }}
        />
        <FilterListbox label="Prazo" options={DUE_OPTIONS} selected={dueFilter} onChange={setDueFilter} single />
        <label style={{ fontSize: 12.5, color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 5 }}>
          Épico
          <select aria-label="Filtrar por épico" value={filter.epic} onChange={(e) => setParam('epico', e.target.value)} style={selectStyle}>
            <option value="">Todos</option>
            <option value="none">Sem épico</option>
            {options.map((o) => <option key={o.key} value={o.key}>{o.title ? `${o.key} ${o.title}` : o.key}</option>)}
          </select>
        </label>
        <label style={{ fontSize: 12.5, color: 'var(--text-2)', display: 'flex', alignItems: 'center', gap: 5 }}>
          Agrupar
          <select aria-label="Agrupar por raia" value={swimlaneMode} onChange={(e) => setSwimlaneMode(e.target.value as SwimlaneMode)} style={selectStyle}>
            <option value="none">Nenhum</option>
            <option value="epic">Épico</option>
            <option value="priority">Prioridade</option>
            <option value="project">Projeto</option>
          </select>
        </label>
        <button
          type="button"
          aria-pressed={filter.waiting}
          onClick={() => setParam('espera', filter.waiting ? '' : '1')}
          style={{
            minHeight: 34, padding: '0 12px', borderRadius: 999, font: 'inherit', fontSize: 12.5, cursor: 'pointer',
            background: filter.waiting ? '#2A2F3A' : 'transparent', color: filter.waiting ? '#fff' : '#C3C8D2',
            border: `1px solid ${filter.waiting ? '#4A505D' : '#2E333E'}`,
          }}
        >
          Esperando você · {waitingCount}
        </button>
        {hasAnyFilter && (
          <button
            type="button"
            onClick={clearAllFilters}
            style={{ background: 'none', border: 0, color: '#9BB8F3', font: 'inherit', fontSize: 12.5, cursor: 'pointer', padding: '4px 6px' }}
          >
            Limpar filtros
          </button>
        )}
      </div>

      {error && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>{error}</p>}
      {isError && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>Não foi possível carregar os cards.</p>}
      {isPending && !isError && <p className="placeholder">Carregando…</p>}

      {(strip.review > 0 || strip.resumable > 0 || strip.live > 0) && (
        <div role="group" aria-label="O que espera por você" style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
          {strip.review > 0 && (
            <button type="button" style={{ ...stripBtn, borderColor: '#3B3364' }} onClick={() => goTo('revisao')}>
              <span style={num}>{strip.review}</span> aguardando sua revisão
              {oldest && <span style={{ color: 'var(--text-2)' }}>· a mais antiga {oldest}</span>}
            </button>
          )}
          {strip.resumable > 0 && (
            <button type="button" style={stripBtn} onClick={() => goTo('pausado')}>
              <span style={num}>{strip.resumable}</span> {strip.resumable === 1 ? 'pausado pronto para retomar' : 'pausados prontos para retomar'}
            </button>
          )}
          {strip.live > 0 && (
            <button type="button" style={stripBtn} onClick={() => goTo('em_andamento')}>
              <span style={num}>{strip.live}</span> {strip.live === 1 ? 'agente ao vivo' : 'agentes ao vivo'}
            </button>
          )}
        </div>
      )}

      {swimlaneMode === 'none' ? (
        renderColumns(cards, 'all', true)
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          {swimlanes.map((lane) => {
            const collapsed = !!collapsedLanes[lane.id]
            return (
              <div key={lane.id} style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <button
                  type="button"
                  aria-expanded={!collapsed}
                  onClick={() => setCollapsedLanes((m) => ({ ...m, [lane.id]: !m[lane.id] }))}
                  style={{
                    display: 'flex', alignItems: 'center', gap: 10, padding: '8px 12px', borderRadius: 8,
                    background: 'var(--surface)', border: '1px solid var(--border)', color: 'var(--text)',
                    font: 'inherit', fontSize: 13.5, fontWeight: 600, cursor: 'pointer', textAlign: 'left',
                  }}
                >
                  <span aria-hidden="true" style={{ fontSize: 11, color: 'var(--text-2)' }}>{collapsed ? '▸' : '▾'}</span>
                  {lane.color && <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: '50%', background: lane.color }} />}
                  <span>{lane.label}</span>
                  <span className="mono" style={pill}>{lane.cards.length}</span>
                  {lane.progress && (
                    <span className="mono" style={{ marginLeft: 'auto', fontSize: 12, color: 'var(--text-2)' }}>
                      {lane.progress.done}/{lane.progress.total} concluídas
                    </span>
                  )}
                </button>
                {!collapsed && renderColumns(lane.cards, lane.id, false)}
              </div>
            )
          })}
        </div>
      )}

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px 24px', fontSize: 12, color: 'var(--text-2)' }}>
        <span>“contexto n/5” = critérios de “pronto para handoff” cumpridos (regra em Configuração); passe o mouse no nome da coluna para ver a regra dela.</span>
        <span>Arrastar um card é permitido; em “Em andamento” sem agente ele aparece como “manual”.</span>
      </div>

      {removal?.kind === 'archive' && <ArchiveDialog card={removal.card} onClose={closeRemoval} onDone={closeRemoval} />}
      {removal?.kind === 'delete' && <DeleteDialog card={removal.card} onClose={closeRemoval} onDone={closeRemoval} />}

      {selectedCard && (
        <CardDrawer
          summary={selectedCard}
          projects={projects}
          onClose={() => setSelectedKey(null)}
        />
      )}
    </div>
  )
}
