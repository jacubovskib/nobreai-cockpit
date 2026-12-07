import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, del, post } from '../api/client'
import { useProjects, useWorktrees } from '../api/queries'
import { displayName, isGroup, useProjectFilter, useWithProject } from '../app/project'
import type { Project, ProjectWorktrees, RemoveNeedsConfirm, RemoveWorktreeResult, Worktree, WorktreeResources, WorktreeSession } from '../api/types'
import { AgentSwatch } from '../ui/AgentSwatch'
import { StatusBadge } from '../ui/StatusBadge'
import { formatBytes, formatPct } from '../ui/bytes'
import { plural } from './boardModel'
import { btn, h2, input, muted, panel } from './card/shared'
import { NewWorktree } from './worktree/NewWorktree'
import { BranchIcon, CardLink, SessionStatus, WorktreeTags, agoText, baseName, detailHref, machinePct, mono } from './worktreeUI'

type WtFilter = 'all' | 'live' | 'cleanup' | 'duplicates' | 'linked'

interface CleanupInfo {
  reason: 'duplicate' | 'merged' | 'prunable' | 'idle'
  label: string
  color: string
  border: string
  bg: string
}

function cleanupInfo(w: Worktree): CleanupInfo | null {
  const gs = w.git_summary
  if (gs?.cleanup_reason) {
    switch (gs.cleanup_reason) {
      case 'duplicate':
        return {
          reason: 'duplicate',
          label: `igual a ${gs.duplicate_of || 'outro'}`,
          color: '#D8CCFF',
          border: 'rgba(167, 139, 250, 0.45)',
          bg: 'rgba(167, 139, 250, 0.14)',
        }
      case 'merged':
        return {
          reason: 'merged',
          label: `integrado em ${gs.base || 'base'}`,
          color: 'var(--ok)',
          border: '#24502C',
          bg: '#162419',
        }
      case 'prunable':
        return {
          reason: 'prunable',
          label: 'pasta removida',
          color: 'var(--err)',
          border: '#4D2427',
          bg: '#1F1416',
        }
      case 'idle':
        return {
          reason: 'idle',
          label: 'ocioso e limpo',
          color: 'var(--warn)',
          border: '#4A3B17',
          bg: '#1E1A12',
        }
    }
  }
  if (!w.main && !w.sessions.some((s) => s.live) && w.cards.length === 0 && !(gs?.dirty)) {
    return {
      reason: 'idle',
      label: 'pronto para limpar',
      color: 'var(--warn)',
      border: '#4A3B17',
      bg: '#1E1A12',
    }
  }
  return null
}

const isCleanupCandidate = (w: Worktree) => cleanupInfo(w) !== null

function removableReason(w: Worktree): string {
  if (w.main || w.bare) return 'Checkout principal'
  if (w.sessions.some((s) => s.live)) return 'Agente ao vivo'
  if (w.locked) return 'Worktree travado'
  return ''
}

interface BulkTarget {
  projectID: number
  w: Worktree
}

interface BulkPending {
  target: BulkTarget
  reason: string
  needsConfirm: boolean
}

function asNeedsConfirm(e: unknown): RemoveNeedsConfirm | null {
  if (!(e instanceof ApiError) || e.status !== 409) return null
  const b = e.body as Partial<RemoveNeedsConfirm> | null
  return b?.needs_confirm ? (b as RemoveNeedsConfirm) : null
}

const btnDanger: React.CSSProperties = { ...btn, borderColor: '#6b2c2c', color: 'var(--err)' }

// resourceLine resume os recursos numa linha: "CPU 15% · 1,2 GB · 3,4 GB em disco".
function resourceLine(r: WorktreeResources) {
  const parts = [r.ready ? `CPU ${formatPct(machinePct(r))}` : 'CPU medindo…', formatBytes(r.rss_bytes)]
  if (r.disk) parts.push(r.disk.measured_at ? `${formatBytes(r.disk.bytes)} em disco` : 'disco medindo…')
  return parts.join(' · ')
}

// agentsLine resume os agentes: vivos com seus cards, ou o último que passou.
function agentsLine(w: Worktree) {
  const live = w.sessions.filter((s) => s.live)
  if (live.length > 0) {
    const keys = [...new Set(live.flatMap((s) => (s.card ? [s.card.key] : [])))]
    return `${live.length} ${live.length === 1 ? 'agente ao vivo' : 'agentes ao vivo'}${keys.length ? ` · ${keys.join(', ')}` : ''}`
  }
  const last = w.sessions[0]
  if (last) return `último agente há ${agoText(last.ended_at ?? last.last_event_at)}`
  return 'Nenhum agente nas últimas 24 h'
}

function MetricBox({ label, value, sub, accent }: { label: string; value: string; sub: string; accent?: string }) {
  return (
    <div style={{ ...panel, gap: 4, padding: '14px 16px' }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <span style={{ fontSize: 11.5, fontWeight: 600, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>{label}</span>
        {accent && <span aria-hidden="true" style={{ width: 7, height: 7, borderRadius: '50%', background: accent }} />}
      </div>
      <span style={{ fontSize: 24, fontWeight: 600, letterSpacing: '-0.02em' }}>{value}</span>
      <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{sub}</span>
    </div>
  )
}

function WorktreeCard({
  projectID, w, onOpenTerminal, openingPath, selectMode, selected, onToggleSelect,
}: {
  projectID: number
  w: Worktree
  onOpenTerminal: (w: Worktree) => void
  openingPath: string
  selectMode: boolean
  selected: boolean
  onToggleSelect: (path: string) => void
}) {
  const withP = useWithProject()
  const name = baseName(w.path)
  const live = w.sessions.some((s) => s.live)
  const cleanup = cleanupInfo(w)
  const gs = w.git_summary
  const firstCard = w.cards[0]
  const href = withP(detailHref(projectID, w.path))
  const cantRemove = removableReason(w)

  return (
    <div
      style={{
        ...panel,
        padding: 0,
        gap: 0,
        overflow: 'hidden',
        borderColor: selected ? '#4E6AA8' : live ? '#1F3A24' : cleanup ? cleanup.border : 'var(--border)',
        boxShadow: selected ? '0 0 0 1px rgba(78, 106, 168, 0.55)' : undefined,
      }}
    >
      {selectMode && (
        <label
          style={{
            display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8,
            padding: '7px 14px', borderBottom: '1px solid var(--border)',
            background: selected ? '#172033' : '#111318',
            fontSize: 12, color: cantRemove ? 'var(--text-2)' : selected ? '#DCE8FF' : 'var(--text-2)',
            cursor: cantRemove ? 'not-allowed' : 'pointer',
          }}
        >
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <input
              type="checkbox"
              aria-label={`Selecionar ${name}`}
              checked={selected}
              disabled={!!cantRemove}
              onChange={() => onToggleSelect(w.path)}
            />
            <span>{selected ? 'Selecionado para remover' : cantRemove || 'Selecionar'}</span>
          </span>
        </label>
      )}
      <Link
        to={href}
        aria-label={`${name} ${w.branch || 'HEAD destacado'}`}
        className="worktree-card"
        style={{
          display: 'flex', flexDirection: 'column', gap: 8, padding: '14px 16px',
          color: 'var(--text)', textDecoration: 'none',
        }}
      >
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
          <span style={{ ...mono, fontSize: 15, fontWeight: 600 }} title={w.path}>{name}</span>
          <WorktreeTags w={w} />
          {cleanup && (
            <span className="badge" style={{ color: cleanup.color, borderColor: cleanup.border, background: cleanup.bg }}>
              {cleanup.label}
            </span>
          )}
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '4px 14px', ...muted }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, color: 'var(--text)' }}>
            <BranchIcon />
            {w.detached || !w.branch ? <span>HEAD destacado</span> : <span style={mono}>{w.branch}</span>}
          </span>
          {w.head && <span style={mono}>{w.head.slice(0, 7)}</span>}
          {gs && (gs.ahead > 0 || gs.behind > 0) && (
            <span className="mono" style={{ fontSize: 11.5, color: 'var(--text-2)' }}>
              {gs.ahead > 0 ? `+${gs.ahead}` : ''}{gs.ahead > 0 && gs.behind > 0 ? ' / ' : ''}{gs.behind > 0 ? `-${gs.behind}` : ''}
            </span>
          )}
          {gs?.dirty && (
            <span style={{ fontSize: 11.5, color: 'var(--warn)' }}>{plural(gs.changes, 'alteração', 'alterações')}</span>
          )}
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, fontSize: 13 }}>
          {live && <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true"><circle cx="4" cy="4" r="3.5" fill="var(--ok)" /></svg>}
          <span style={{ color: live ? 'var(--text)' : 'var(--text-2)' }}>{agentsLine(w)}</span>
          {w.cards.length > 0 && <span style={muted}>· {plural(w.cards.length, 'card no branch', 'cards no branch')}</span>}
        </div>
        {w.resources && <span style={{ ...mono, fontSize: 12, color: 'var(--text-2)' }}>{resourceLine(w.resources)}</span>}
      </Link>

      {/* Ações rápidas fora do link principal */}
      <div
        style={{
          display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, padding: '8px 12px',
          borderTop: '1px solid var(--border)', background: '#111318',
        }}
      >
        <button
          type="button"
          style={{ ...btn, minHeight: 28, padding: '0 9px', fontSize: 12 }}
          disabled={openingPath === w.path}
          onClick={() => onOpenTerminal(w)}
        >
          {openingPath === w.path ? 'Abrindo…' : 'Abrir terminal'}
        </button>
        {firstCard && (
          <Link to={withP(`/cards/${firstCard.key}`)} style={{ ...btn, minHeight: 28, padding: '0 9px', fontSize: 12 }}>
            {firstCard.key}
          </Link>
        )}
        {!w.main && (
          <Link
            to={href}
            style={{ ...btn, minHeight: 28, padding: '0 9px', fontSize: 12, marginLeft: 'auto', color: cleanup ? 'var(--warn)' : 'var(--text-2)' }}
          >
            {cleanup ? 'Limpar' : 'Detalhes'}
          </Link>
        )}
      </div>
    </div>
  )
}

function OrphanRow({ s }: { s: WorktreeSession }) {
  return (
    <li style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 8, background: '#0F1116' }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <AgentSwatch agent={s.agent} />
        <SessionStatus s={s} />
      </div>
      <span style={{ ...mono, fontSize: 12.5 }}>{s.worktree}</span>
      {s.card ? (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
          <CardLink c={s.card} />
          <StatusBadge column={s.card.column} />
        </div>
      ) : (
        <span style={muted}>sem card</span>
      )}
    </li>
  )
}

function ProjectSection({
  p, all, worktrees, onOpenTerminal, openingPath, selectMode, selectedPaths, onToggleSelect,
}: {
  p: ProjectWorktrees
  all: Project[]
  worktrees: Worktree[]
  onOpenTerminal: (w: Worktree) => void
  openingPath: string
  selectMode: boolean
  selectedPaths: Set<string>
  onToggleSelect: (path: string) => void
}) {
  const group = isGroup(p.project)
  const live = worktrees.reduce((n, w) => n + w.sessions.filter((s) => s.live).length, 0)
  const measured = worktrees.flatMap((w) => (w.resources?.ready ? [w.resources] : []))
  const cpu = measured.reduce((n, r) => n + machinePct(r), 0)
  const mem = worktrees.reduce((n, w) => n + (w.resources?.rss_bytes ?? 0), 0)
  const id = `proj-${p.project.id}`
  return (
    <section aria-labelledby={id} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', gap: '4px 12px' }}>
        <h2 id={id} style={{ ...h2, fontSize: 17 }}>{displayName(p.project, all)}</h2>
        {group ? <span style={muted}>grupo</span> : <span style={{ ...mono, fontSize: 12, color: 'var(--text-2)' }}>{p.project.path}</span>}
        {!p.error && !group && (
          <span style={muted}>
            {plural(worktrees.length, 'worktree', 'worktrees')} · {live} {live === 1 ? 'agente ao vivo' : 'agentes ao vivo'}
            {measured.length > 0 && ` · ${formatPct(cpu)} da CPU · ${formatBytes(mem)} de memória`}
          </span>
        )}
      </div>
      {p.error && <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>{p.error}</p>}
      {worktrees.length > 0 && (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 310px), 1fr))', gap: 12, alignItems: 'start' }}>
          {worktrees.map((w) => (
            <WorktreeCard
              key={w.path}
              projectID={p.project.id}
              w={w}
              onOpenTerminal={onOpenTerminal}
              openingPath={openingPath}
              selectMode={selectMode}
              selected={selectedPaths.has(w.path)}
              onToggleSelect={onToggleSelect}
            />
          ))}
        </div>
      )}
      {p.orphans.length > 0 && (
        <section aria-labelledby={`${id}-orfas`} style={{ ...panel, borderColor: '#4A3B17' }}>
          <h3 id={`${id}-orfas`} style={h2}>Sessões em worktrees que não existem mais</h3>
          <p style={{ ...muted, margin: 0 }}>O diretório foi removido com a sessão ainda aberta.</p>
          <ul
            tabIndex={0}
            className="scroll-list"
            style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 240, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
          >
            {p.orphans.map((s) => <OrphanRow key={s.id} s={s} />)}
          </ul>
        </section>
      )}
    </section>
  )
}

export function Worktrees() {
  const { data, isPending, isError } = useWorktrees()
  const { ids, projectId } = useProjectFilter()
  const withP = useWithProject()
  const projects = useProjects().data
  const location = useLocation()
  const navigate = useNavigate()
  const qc = useQueryClient()
  // O aviso (branch mantido) vem no estado do histórico: guarda e limpa o
  // estado, para recarregar a página não repetir o aviso.
  const stateNotice = (location.state as { notice?: string } | null)?.notice
  const [notice, setNotice] = useState(stateNotice ?? '')
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<WtFilter>('all')
  const [termErr, setTermErr] = useState('')
  const [openingPath, setOpeningPath] = useState('')
  const [suggestionsOpen, setSuggestionsOpen] = useState(true)
  const [selectMode, setSelectMode] = useState(false)
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(() => new Set())
  const [alsoBranch, setAlsoBranch] = useState(false)
  const [bulkConfirm, setBulkConfirm] = useState(false)
  const [bulkBusy, setBulkBusy] = useState(false)
  const [bulkPending, setBulkPending] = useState<BulkPending[]>([])

  useEffect(() => {
    if (stateNotice) navigate({ pathname: location.pathname, search: location.search }, { replace: true, state: null })
  }, [stateNotice, location.pathname, location.search, navigate])

  const openTerm = useMutation({
    mutationFn: (w: Worktree) => {
      setOpeningPath(w.path)
      setTermErr('')
      return post<{ id: string }>('/api/terminals', {
        dir: w.path,
        card_key: w.cards[0]?.key,
        resume_key: w.cards[0]?.key,
      })
    },
    onSuccess: (t) => {
      setOpeningPath('')
      navigate(withP(`/terminals?id=${encodeURIComponent(t.id)}`))
    },
    onError: (e: Error) => {
      setOpeningPath('')
      setTermErr(e.message)
    },
  })

  if (isError) return <p role="alert" style={{ color: 'var(--err)' }}>Não foi possível carregar os worktrees.</p>
  if (isPending || !data) return <p className="placeholder">Carregando…</p>

  // Um app de monorepo não tem worktree próprio: mostra a seção do pai.
  const sectionIds = ids === null ? null : ids.map((id) => {
    const p = projects?.find((x) => x.id === id)
    const parent = p?.parent_id == null ? undefined : projects?.find((x) => x.id === p.parent_id)
    return parent && !isGroup(parent) ? parent.id : id
  })
  const shown = data.filter((p) => sectionIds === null || sectionIds.includes(p.project.id))
  const all = data.map((p) => p.project)
  const shownIds = new Set(shown.map((p) => p.project.id))
  const repoProjects = shown.map((p) => p.project).filter((p) => !isGroup(p) && p.path !== '')

  const allShownWts = shown.flatMap((p) => p.worktrees)
  const totalWts = allShownWts.length
  const linkedWts = allShownWts.filter((w) => !w.main).length
  const liveAgents = allShownWts.reduce((n, w) => n + w.sessions.filter((s) => s.live).length, 0)
  const cleanupEntries = shown.flatMap((p) =>
    p.worktrees.flatMap((w) => {
      const info = cleanupInfo(w)
      return info ? [{ project: p.project, w, info }] : []
    }),
  )
  const duplicateCount = cleanupEntries.filter((e) => e.info.reason === 'duplicate').length
  const cleanupDisk = cleanupEntries.reduce((n, e) => n + (e.w.resources?.disk?.measured_at ? e.w.resources.disk.bytes : 0), 0)
  const totalDisk = allShownWts.reduce((n, w) => n + (w.resources?.disk?.measured_at ? w.resources.disk.bytes : 0), 0)

  const term = search.trim().toLowerCase()
  const matchesWt = (w: Worktree) => {
    if (filter === 'live' && !w.sessions.some((s) => s.live)) return false
    if (filter === 'cleanup' && !isCleanupCandidate(w)) return false
    if (filter === 'duplicates' && cleanupInfo(w)?.reason !== 'duplicate') return false
    if (filter === 'linked' && w.main) return false
    if (term) {
      const hay = [baseName(w.path), w.path, w.branch, ...w.cards.map((c) => `${c.key} ${c.title}`)].join(' ').toLowerCase()
      if (!hay.includes(term)) return false
    }
    return true
  }

  const targetByPath = new Map<string, BulkTarget>()
  for (const p of shown) {
    for (const w of p.worktrees) targetByPath.set(w.path, { projectID: p.project.id, w })
  }
  const removableCleanup = cleanupEntries.filter((e) => !removableReason(e.w))
  const visibleRemovable: BulkTarget[] = shown.flatMap((p) =>
    p.worktrees.filter((w) => matchesWt(w) && !removableReason(w)).map((w) => ({ projectID: p.project.id, w })),
  )
  const selectedTargets: BulkTarget[] = [...selectedPaths].flatMap((path) => {
    const t = targetByPath.get(path)
    return t && !removableReason(t.w) ? [t] : []
  })
  const selectedDisk = selectedTargets.reduce((n, t) => n + (t.w.resources?.disk?.measured_at ? t.w.resources.disk.bytes : 0), 0)
  const allVisibleSelected = visibleRemovable.length > 0 && visibleRemovable.every((t) => selectedPaths.has(t.w.path))

  const toggleSelect = (path: string) => {
    setSelectedPaths((prev) => {
      const next = new Set(prev)
      if (next.has(path)) next.delete(path)
      else next.add(path)
      return next
    })
    setBulkConfirm(false)
    setBulkPending([])
  }

  const exitSelectMode = () => {
    setSelectMode(false)
    setSelectedPaths(new Set())
    setBulkConfirm(false)
    setBulkPending([])
  }

  const toggleSelectMode = () => {
    if (selectMode) exitSelectMode()
    else {
      setSelectMode(true)
      setBulkConfirm(false)
      setBulkPending([])
    }
  }

  const toggleSelectAllVisible = () => {
    if (selectMode && allVisibleSelected) {
      setSelectedPaths(new Set())
      setBulkConfirm(false)
    } else {
      setSelectMode(true)
      setSelectedPaths(new Set(visibleRemovable.map((t) => t.w.path)))
      setBulkConfirm(false)
      setBulkPending([])
    }
  }

  const startRemoveSuggested = () => {
    setSelectMode(true)
    setSelectedPaths(new Set(removableCleanup.map((e) => e.w.path)))
    setBulkConfirm(true)
    setBulkPending([])
  }

  const runBulkDelete = async (targets: BulkTarget[], force: boolean) => {
    if (targets.length === 0) return
    setBulkBusy(true)
    setBulkPending([])
    setTermErr('')
    const removed = new Set<string>()
    const kept: string[] = []
    const failed: BulkPending[] = []
    for (const target of targets) {
      const hasBranch = !!target.w.branch && !target.w.detached
      try {
        const r = await del<RemoveWorktreeResult>('/api/worktrees', {
          project: target.projectID,
          path: target.w.path,
          force,
          delete_branch: hasBranch && alsoBranch,
        })
        removed.add(target.w.path)
        if (r.branch_kept_reason) kept.push(`${target.w.branch} (${r.branch_kept_reason})`)
      } catch (e) {
        const nc = asNeedsConfirm(e)
        if (nc) {
          failed.push({ target, reason: nc.error || 'alterações não commitadas ou processos ativos', needsConfirm: true })
        } else {
          failed.push({ target, reason: e instanceof Error ? e.message : 'erro ao remover', needsConfirm: false })
        }
      }
    }
    qc.removeQueries({ queryKey: ['worktrees', 'detail'] })
    qc.invalidateQueries({ queryKey: ['worktrees'] })
    setBulkBusy(false)
    setBulkConfirm(false)
    if (removed.size > 0) {
      const msg = `${plural(removed.size, 'worktree removido', 'worktrees removidos')}.`
      setNotice(kept.length > 0 ? `${msg} Branches mantidos: ${kept.join(', ')}.` : msg)
    }
    if (failed.length === 0) {
      exitSelectMode()
    } else {
      setSelectedPaths(new Set(failed.map((f) => f.target.w.path)))
      setBulkPending(failed)
    }
  }

  return (
    <div style={{ maxWidth: 1220, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 20 }}>
      <header style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-end', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          <h1 style={{ fontSize: 26, fontWeight: 600, letterSpacing: '-0.02em' }}>Worktrees</h1>
          <p style={{ margin: 0, color: 'var(--text-2)', fontSize: 13.5 }}>
            Crie, monitore e limpe worktrees git dos seus agentes · atualizado ao vivo
          </p>
        </div>
        <NewWorktree projects={repoProjects} defaultProjectId={projectId} onCreated={setNotice} />
      </header>

      {totalWts > 0 && (
        <section aria-label="Resumo de worktrees" style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 12 }}>
          <MetricBox label="Worktrees" value={String(totalWts)} sub={`${linkedWts} ${linkedWts === 1 ? 'ligado' : 'ligados'}`} />
          <MetricBox label="Agentes ao vivo" value={String(liveAgents)} sub={liveAgents > 0 ? 'em execução agora' : 'nenhum rodando'} accent={liveAgents > 0 ? 'var(--ok)' : undefined} />
          <MetricBox
            label="Prontos para limpar"
            value={String(cleanupEntries.length)}
            sub={
              duplicateCount > 0
                ? `${duplicateCount} ${duplicateCount === 1 ? 'igual' : 'iguais'}${cleanupDisk > 0 ? ` · ${formatBytes(cleanupDisk)}` : ''}`
                : cleanupDisk > 0 ? `${formatBytes(cleanupDisk)} liberáveis` : 'ligados sem agente ou card'
            }
            accent={cleanupEntries.length > 0 ? 'var(--warn)' : undefined}
          />
          <MetricBox label="Disco ocupado" value={totalDisk > 0 ? formatBytes(totalDisk) : '—'} sub="soma dos worktrees medidos" />
        </section>
      )}

      {cleanupEntries.length > 0 && (
        <section aria-labelledby="cleanup-sug-t" style={{ ...panel, gap: 10, padding: '14px 16px', borderColor: '#4A3B17' }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <h2 id="cleanup-sug-t" style={h2}>Sugestões de limpeza</h2>
              <span className="badge" style={{ color: 'var(--warn)', borderColor: '#4A3B17', background: '#1E1A12' }}>
                {cleanupEntries.length}{cleanupDisk > 0 ? ` · ${formatBytes(cleanupDisk)} liberáveis` : ''}
              </span>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              {removableCleanup.length > 0 && (
                <button
                  type="button"
                  style={{ ...btnDanger, minHeight: 28, padding: '0 10px', fontSize: 12 }}
                  disabled={bulkBusy}
                  onClick={startRemoveSuggested}
                >
                  Remover todos indicados ({removableCleanup.length})
                </button>
              )}
              <button
                type="button"
                style={{ ...btn, minHeight: 28, padding: '0 10px', fontSize: 12 }}
                aria-expanded={suggestionsOpen}
                onClick={() => setSuggestionsOpen((v) => !v)}
              >
                {suggestionsOpen ? 'Ocultar' : 'Mostrar'}
              </button>
            </div>
          </div>
          {suggestionsOpen && (
            <ul
              aria-label="Lista de sugestões de limpeza"
              tabIndex={0}
              className="scroll-list"
              style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 6, maxHeight: 260, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
            >
              {cleanupEntries.map(({ project, w, info }) => (
                <li
                  key={w.path}
                  style={{
                    display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8,
                    padding: '8px 10px', borderRadius: 8, background: '#0F1116', border: '1px solid #1E222C', fontSize: 13,
                  }}
                >
                  <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, minWidth: 0 }}>
                    <span className="mono" style={{ fontWeight: 600 }}>{baseName(w.path)}</span>
                    <span style={{ color: 'var(--text-2)', fontSize: 12 }}>{project.name}</span>
                    {w.branch && <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{w.branch}</span>}
                    <span className="badge" style={{ color: info.color, borderColor: info.border, background: info.bg }}>{info.label}</span>
                    {w.resources?.disk?.measured_at && (
                      <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{formatBytes(w.resources.disk.bytes)}</span>
                    )}
                  </div>
                  <Link
                    to={withP(detailHref(project.id, w.path))}
                    style={{ ...btn, minHeight: 28, padding: '0 10px', fontSize: 12, color: 'var(--warn)' }}
                  >
                    Revisar e remover
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      {totalWts > 0 && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
          <input
            type="search"
            aria-label="Buscar worktree"
            placeholder="Buscar por branch, pasta ou card"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            style={{ ...input, width: 240, minHeight: 34, fontSize: 13 }}
          />
          <div role="group" aria-label="Filtrar worktrees" style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
            {([
              ['all', `Todos (${totalWts})`],
              ['live', `Ao vivo (${allShownWts.filter((w) => w.sessions.some((s) => s.live)).length})`],
              ['cleanup', `Prontos para limpar (${cleanupEntries.length})`],
              ...(duplicateCount > 0 ? [['duplicates', `Iguais (${duplicateCount})`] as [WtFilter, string]] : []),
              ['linked', `Ligados (${linkedWts})`],
            ] as [WtFilter, string][]).map(([id, label]) => {
              const active = filter === id
              return (
                <button
                  key={id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setFilter(id)}
                  style={{
                    minHeight: 34, padding: '0 12px', borderRadius: 999, font: 'inherit', fontSize: 12.5, cursor: 'pointer',
                    background: active ? '#2A2F3A' : 'transparent', color: active ? '#fff' : '#C3C8D2',
                    border: `1px solid ${active ? '#4A505D' : '#2E333E'}`,
                  }}
                >
                  {label}
                </button>
              )
            })}
          </div>
          {visibleRemovable.length > 0 && (
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginLeft: 'auto' }}>
              <button
                type="button"
                aria-pressed={selectMode}
                disabled={bulkBusy}
                onClick={toggleSelectMode}
                style={{
                  ...btn, minHeight: 34, padding: '0 12px', fontSize: 12.5,
                  background: selectMode ? '#222836' : 'transparent',
                  borderColor: selectMode ? '#4E6AA8' : '#2E333E',
                }}
              >
                {selectMode ? 'Cancelar seleção' : 'Selecionar'}
              </button>
              <button
                type="button"
                disabled={bulkBusy}
                onClick={toggleSelectAllVisible}
                style={{ ...btn, minHeight: 34, padding: '0 12px', fontSize: 12.5 }}
              >
                {selectMode && allVisibleSelected ? 'Desmarcar todos' : `Selecionar todos (${visibleRemovable.length})`}
              </button>
            </div>
          )}
        </div>
      )}

      {selectMode && (
        <section
          aria-label="Ações em lote"
          style={{
            ...panel,
            padding: '12px 16px',
            gap: 10,
            borderColor: selectedTargets.length > 0 ? '#4E6AA8' : 'var(--border)',
            background: '#131722',
          }}
        >
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12, fontSize: 13 }}>
              <strong>
                {selectedTargets.length === 0
                  ? 'Selecione os worktrees que deseja remover'
                  : plural(selectedTargets.length, 'worktree selecionado', 'worktrees selecionados')}
              </strong>
              {selectedDisk > 0 && <span className="mono" style={{ fontSize: 12, color: 'var(--text-2)' }}>{formatBytes(selectedDisk)}</span>}
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12.5, color: 'var(--text-2)', cursor: 'pointer' }}>
                <input
                  type="checkbox"
                  checked={alsoBranch}
                  disabled={bulkBusy}
                  onChange={(e) => setAlsoBranch(e.target.checked)}
                />
                Também apagar branches integrados
              </label>
            </div>
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
              {!bulkConfirm ? (
                <button
                  type="button"
                  style={{ ...btnDanger, minHeight: 32, padding: '0 12px', fontSize: 12.5, opacity: selectedTargets.length === 0 || bulkBusy ? 0.5 : 1 }}
                  disabled={selectedTargets.length === 0 || bulkBusy}
                  onClick={() => setBulkConfirm(true)}
                >
                  Remover selecionados ({selectedTargets.length})
                </button>
              ) : (
                <>
                  <button
                    type="button"
                    style={{ ...btnDanger, minHeight: 32, padding: '0 12px', fontSize: 12.5, background: '#2C1518' }}
                    disabled={bulkBusy || selectedTargets.length === 0}
                    onClick={() => runBulkDelete(selectedTargets, false)}
                  >
                    {bulkBusy ? 'Removendo…' : `Confirmar remoção (${selectedTargets.length})`}
                  </button>
                  <button
                    type="button"
                    style={{ ...btn, minHeight: 32, padding: '0 12px', fontSize: 12.5 }}
                    disabled={bulkBusy}
                    onClick={() => setBulkConfirm(false)}
                  >
                    Cancelar
                  </button>
                </>
              )}
            </div>
          </div>
          {bulkConfirm && selectedTargets.length > 0 && (
            <p style={{ margin: 0, fontSize: 12.5, color: 'var(--text-2)' }}>
              Excluir {plural(selectedTargets.length, 'pasta de worktree', 'pastas de worktree')}? Arquivos ignorados pelo git (como .env e node_modules) também serão apagados.
            </p>
          )}
          {bulkPending.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 8, borderTop: '1px solid var(--border)' }}>
              <span style={{ fontSize: 12.5, color: 'var(--warn)' }}>
                {plural(bulkPending.length, 'worktree não foi removido', 'worktrees não foram removidos')}:
              </span>
              <ul className="scroll-list" style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 160, overflowY: 'auto' }}>
                {bulkPending.map((p) => (
                  <li key={p.target.w.path} style={{ fontSize: 12.5, display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                    <span className="mono">{baseName(p.target.w.path)}</span>
                    <span style={{ color: p.needsConfirm ? 'var(--warn)' : 'var(--err)' }}>{p.reason}</span>
                  </li>
                ))}
              </ul>
              {bulkPending.some((p) => p.needsConfirm) && (
                <div>
                  <button
                    type="button"
                    style={{ ...btnDanger, minHeight: 30, padding: '0 12px', fontSize: 12 }}
                    disabled={bulkBusy}
                    onClick={() => runBulkDelete(bulkPending.filter((p) => p.needsConfirm).map((p) => p.target), true)}
                  >
                    {bulkBusy ? 'Removendo…' : `Forçar remoção (${bulkPending.filter((p) => p.needsConfirm).length})`}
                  </button>
                </div>
              )}
            </div>
          )}
        </section>
      )}

      {notice && <p role="status" style={{ margin: 0, fontSize: 13, color: 'var(--warn)' }}>{notice}</p>}
      {termErr && <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>{termErr}</p>}

      {data.length === 0 && (
        <p style={{ margin: 0, color: 'var(--text-2)' }}>
          Nenhum projeto cadastrado. Cadastre com <span style={mono}>nobre project add</span> ou em <Link to="/config">Configuração</Link>.
        </p>
      )}
      {data.length > 0 && shown.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum worktree neste projeto.</p>}

      {shown.filter((p) => p.project.parent_id == null || !shownIds.has(p.project.parent_id)).map((p) => {
        const filteredWts = p.worktrees.filter(matchesWt)
        const children = shown.filter((c) => c.project.parent_id === p.project.id)
        if ((filter !== 'all' || term) && filteredWts.length === 0 && children.every((c) => c.worktrees.filter(matchesWt).length === 0)) {
          return null
        }
        return (
          <div key={p.project.id} style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
            <ProjectSection
              p={p}
              all={all}
              worktrees={filteredWts}
              onOpenTerminal={(w) => openTerm.mutate(w)}
              openingPath={openingPath}
              selectMode={selectMode}
              selectedPaths={selectedPaths}
              onToggleSelect={toggleSelect}
            />
            {children.map((c) => {
              const childWts = c.worktrees.filter(matchesWt)
              if ((filter !== 'all' || term) && childWts.length === 0) return null
              return (
                <div key={c.project.id} style={{ marginLeft: 20, paddingLeft: 16, borderLeft: '2px solid var(--border)' }}>
                  <ProjectSection
                    p={c}
                    all={all}
                    worktrees={childWts}
                    onOpenTerminal={(w) => openTerm.mutate(w)}
                    openingPath={openingPath}
                    selectMode={selectMode}
                    selectedPaths={selectedPaths}
                    onToggleSelect={toggleSelect}
                  />
                </div>
              )
            })}
          </div>
        )
      })}
    </div>
  )
}
