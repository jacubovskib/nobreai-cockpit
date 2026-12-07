import { useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery } from '@tanstack/react-query'
import { ApiError, get, post } from '../api/client'
import { useWithProject } from '../app/project'
import { useWorktreeDetail } from '../api/queries'
import type { GitDetail, ProcDetail, WorktreeDetail, WorktreeResources, WorktreeSessionDetail } from '../api/types'
import { AgentSwatch } from '../ui/AgentSwatch'
import { Credits, Money } from '../ui/Money'
import { StatusBadge } from '../ui/StatusBadge'
import { Tokens } from '../ui/Tokens'
import { formatBytes, formatPct } from '../ui/bytes'
import { plural } from './boardModel'
import { ErrorLine, btn, btnPrimary, h2, muted, panel } from './card/shared'
import { RemoveWorktree } from './worktree/RemoveWorktree'
import { BranchIcon, CardLink, SessionStatus, WorktreeTags, agoText, baseName, machinePct, mono, oneDec } from './worktreeUI'

const cell: React.CSSProperties = { padding: '7px 10px', textAlign: 'left', whiteSpace: 'nowrap' }
const num: React.CSSProperties = { ...cell, textAlign: 'right' }
const listReset: React.CSSProperties = { margin: 0, padding: 0, listStyle: 'none' }

function Section({ title, aside, children }: { title: string; aside?: React.ReactNode; children: React.ReactNode }) {
  const id = `sec-${title.toLowerCase().replace(/[^a-z]+/g, '-')}`
  return (
    <section aria-labelledby={id} style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
        <h2 id={id} style={h2}>{title}</h2>
        {aside && <span style={muted}>{aside}</span>}
      </div>
      {children}
    </section>
  )
}

function Stat({ label, value, sub, title }: { label: string; value: string; sub?: string; title?: string }) {
  return (
    <div title={title} style={{ display: 'flex', flexDirection: 'column', gap: 2, padding: 12, borderRadius: 8, background: '#0F1116', minWidth: 0 }}>
      <span style={{ fontSize: 11.5, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>{label}</span>
      <span style={{ fontSize: 22, fontWeight: 600, letterSpacing: '-0.01em' }}>{value}</span>
      {sub && <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{sub}</span>}
    </div>
  )
}

function Resources({ r, procs }: { r: WorktreeResources; procs: ProcDetail[] }) {
  const cores = r.cpu_pct / 100
  const d = r.disk
  return (
    <Section title="Recursos" aside="processos com o diretório neste worktree e os que eles abriram · a cada 5 s">
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: 10 }}>
        <Stat label="CPU" value={r.ready ? formatPct(machinePct(r)) : 'medindo…'} sub={r.ready ? `${oneDec.format(cores)} de ${r.cpu_cores} núcleos` : undefined} />
        <Stat label="Memória" value={formatBytes(r.rss_bytes)} sub="RSS somado" title="Páginas compartilhadas contam mais de uma vez" />
        <Stat label="Processos" value={String(r.procs)} />
        {d && <Stat label="Disco" value={d.measured_at ? formatBytes(d.bytes) : 'medindo…'} sub={d.measured_at ? (d.pending ? 'atualizando…' : `medido há ${agoText(d.measured_at)}`) : undefined} title="Sem os worktrees aninhados" />}
      </div>
      {procs.length > 0 && (
        <div className="scroll-list" tabIndex={0} style={{ overflow: 'auto', maxHeight: 300, overscrollBehavior: 'contain', paddingRight: 4 }}>
          <table aria-label="Processos" style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
            <thead style={{ position: 'sticky', top: 0, background: 'var(--surface)', zIndex: 1 }}>
              <tr style={{ color: 'var(--text-2)' }}>
                <th scope="col" style={cell}>Processo</th>
                <th scope="col" style={num}>PID</th>
                <th scope="col" style={num} title="100% = 1 núcleo">CPU</th>
                <th scope="col" style={num}>Memória</th>
                <th scope="col" style={cell}>Diretório</th>
              </tr>
            </thead>
            <tbody>
              {procs.map((p) => (
                <tr key={p.pid} style={{ borderTop: '1px solid var(--border)' }}>
                  <td style={{ ...cell, ...mono }}>{p.comm}</td>
                  <td style={{ ...num, ...mono, color: 'var(--text-2)' }}>{p.pid}</td>
                  <td style={{ ...num, ...mono }}>{r.ready ? formatPct(p.cpu_pct) : '—'}</td>
                  <td style={{ ...num, ...mono }}>{formatBytes(p.rss_bytes)}</td>
                  <td style={{ ...cell, ...mono, color: 'var(--text-2)', maxWidth: 360, overflow: 'hidden', textOverflow: 'ellipsis' }} title={p.cwd}>{p.cwd}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  )
}

const statusLabel: Record<string, string> = { '??': 'novo', M: 'modificado', A: 'adicionado', D: 'removido', R: 'renomeado', C: 'copiado', U: 'conflito' }
function fileLabel(code: string) {
  if (code === '??') return statusLabel['??']
  const c = code.trim()[0] ?? ''
  return statusLabel[c] ?? code
}

function FileDiffBox({ projectId, wtPath, file, scope = 'working' }: { projectId: number; wtPath: string; file: string; scope?: 'working' | 'branch' }) {
  const q = useQuery({
    queryKey: ['worktrees', 'diff', projectId, wtPath, file, scope],
    queryFn: () => {
      const qs = new URLSearchParams({ project: String(projectId), path: wtPath, file })
      if (scope === 'branch') qs.set('scope', 'branch')
      return get<{ diff: string }>(`/api/worktrees/diff?${qs}`)
    },
    retry: false,
  })
  if (q.isPending) return <p style={{ ...muted, margin: '4px 0 8px' }}>Carregando diff…</p>
  if (q.error) return <p role="alert" style={{ margin: '4px 0 8px', fontSize: 12.5, color: 'var(--err)' }}>{(q.error as Error).message}</p>
  const diff = q.data?.diff ?? ''
  if (!diff) return <p style={{ ...muted, margin: '4px 0 8px' }}>Sem alterações visíveis.</p>
  return (
    <pre
      className="mono scroll-list"
      style={{
        margin: '6px 0 10px', padding: '10px 12px', borderRadius: 8, background: '#0B0D12',
        border: '1px solid #1E2433', fontSize: 12, lineHeight: 1.45, maxHeight: 340, overflow: 'auto',
      }}
    >
      {diff.split('\n').map((line, i) => {
        const color = line.startsWith('+') && !line.startsWith('+++')
          ? '#6EE7B7'
          : line.startsWith('-') && !line.startsWith('---')
            ? '#FCA5A5'
            : line.startsWith('@@')
              ? '#93C5FD'
              : 'var(--text)'
        return <div key={i} style={{ color }}>{line}</div>
      })}
    </pre>
  )
}

function Git({ g, branch, projectId, wtPath }: { g: GitDetail; branch: string; projectId: number; wtPath: string }) {
  const [openFile, setOpenFile] = useState<string | null>(null)
  const [openBranchFile, setOpenBranchFile] = useState<string | null>(null)
  const counts = [
    g.staged && plural(g.staged, 'preparado', 'preparados'),
    g.modified && plural(g.modified, 'modificado', 'modificados'),
    g.untracked && plural(g.untracked, 'novo', 'novos'),
    g.conflicts && plural(g.conflicts, 'conflito', 'conflitos'),
  ].filter(Boolean)
  const branchFiles = g.branch_files ?? []
  const branchCommits = g.branch_commits ?? []

  return (
    <Section
      title="Git"
      aside={
        g.compared
          ? g.merge_conflict
            ? <span style={{ color: 'var(--err)', fontWeight: 500 }}>Possível conflito com {g.base}</span>
            : g.merged_in_base
              ? <span style={{ color: 'var(--ok)', fontWeight: 500 }}>Já integrado em {g.base}</span>
              : <span style={{ color: 'var(--ok)' }}>Sem conflito com {g.base}</span>
          : undefined
      }
    >
      {g.error && <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--warn)' }}>{g.error}</p>}
      {g.compared && (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
          <p style={{ margin: 0, fontSize: 14 }}>
            <span style={mono}>{branch}</span> está {g.ahead} à frente e {g.behind} atrás de <span style={mono}>{g.base}</span>
          </p>
          {(g.added_total || g.removed_total) ? (
            <span className="badge mono" style={{ fontSize: 11.5 }}>
              <span style={{ color: '#6EE7B7' }}>+{g.added_total ?? 0}</span>
              {' / '}
              <span style={{ color: '#FCA5A5' }}>-{g.removed_total ?? 0}</span>
            </span>
          ) : null}
        </div>
      )}
      {!g.error && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <span style={{ fontSize: 12, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>Alterações locais</span>
          <span style={{ fontSize: 13 }}>{counts.length ? counts.join(' · ') : 'Árvore limpa: nenhuma alteração pendente.'}</span>
          {g.files.length > 0 && (
            <ul
              aria-label="Arquivos alterados"
              tabIndex={0}
              className="scroll-list"
              style={{ ...listReset, display: 'flex', flexDirection: 'column', gap: 4, maxHeight: openFile ? 480 : 280, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
            >
              {g.files.map((f) => {
                const expanded = openFile === f.path
                return (
                  <li key={f.path} style={{ display: 'flex', flexDirection: 'column' }}>
                    <button
                      type="button"
                      aria-expanded={expanded}
                      onClick={() => setOpenFile(expanded ? null : f.path)}
                      style={{
                        display: 'grid', gridTemplateColumns: '90px minmax(0, 1fr) auto', gap: 10, fontSize: 12.5,
                        padding: '4px 6px', borderRadius: 6, border: 0, background: expanded ? '#191D26' : 'transparent',
                        color: 'inherit', font: 'inherit', textAlign: 'left', cursor: 'pointer', alignItems: 'center',
                      }}
                    >
                      <span style={{ color: f.code === '??' ? 'var(--ok)' : 'var(--text-2)' }}>{fileLabel(f.code)}</span>
                      <span style={{ ...mono, overflowWrap: 'anywhere' }}>{f.path}</span>
                      <span style={{ fontSize: 11.5, color: 'var(--text-2)' }}>{expanded ? 'ocultar diff' : 'ver diff'}</span>
                    </button>
                    {expanded && <FileDiffBox projectId={projectId} wtPath={wtPath} file={f.path} />}
                  </li>
                )
              })}
            </ul>
          )}
          {g.total_files > g.files.length && <span style={muted}>e mais {g.total_files - g.files.length} arquivos</span>}
        </div>
      )}
      {branchFiles.length > 0 && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 10, borderTop: '1px solid var(--border)' }}>
          <span style={{ fontSize: 12, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>
            Arquivos da branch vs {g.base} ({branchFiles.length})
          </span>
          <ul
            aria-label="Arquivos da branch"
            tabIndex={0}
            className="scroll-list"
            style={{ ...listReset, display: 'flex', flexDirection: 'column', gap: 4, maxHeight: openBranchFile ? 480 : 280, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
          >
            {branchFiles.map((bf) => {
              const expanded = openBranchFile === bf.path
              return (
                <li key={bf.path} style={{ display: 'flex', flexDirection: 'column' }}>
                  <button
                    type="button"
                    aria-expanded={expanded}
                    onClick={() => setOpenBranchFile(expanded ? null : bf.path)}
                    style={{
                      display: 'grid', gridTemplateColumns: 'minmax(0, 1fr) auto auto', gap: 10, fontSize: 12.5,
                      padding: '4px 6px', borderRadius: 6, border: 0, background: expanded ? '#191D26' : 'transparent',
                      color: 'inherit', font: 'inherit', textAlign: 'left', cursor: 'pointer', alignItems: 'center',
                    }}
                  >
                    <span style={{ ...mono, overflowWrap: 'anywhere' }}>{bf.path}</span>
                    <span className="mono" style={{ fontSize: 11.5 }}>
                      {bf.binary ? 'binário' : (
                        <>
                          <span style={{ color: '#6EE7B7' }}>+{bf.added}</span>{' '}
                          <span style={{ color: '#FCA5A5' }}>-{bf.removed}</span>
                        </>
                      )}
                    </span>
                    <span style={{ fontSize: 11.5, color: 'var(--text-2)' }}>{expanded ? 'ocultar' : 'diff'}</span>
                  </button>
                  {expanded && <FileDiffBox projectId={projectId} wtPath={wtPath} file={bf.path} scope="branch" />}
                </li>
              )
            })}
          </ul>
        </div>
      )}
      {branchCommits.length > 0 && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 10, borderTop: '1px solid var(--border)' }}>
          <span style={{ fontSize: 12, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>
            Commits exclusivos desta branch ({branchCommits.length})
          </span>
          <ol
            aria-label="Commits exclusivos da branch"
            tabIndex={0}
            className="scroll-list"
            style={{ ...listReset, display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 240, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
          >
            {branchCommits.map((c) => (
              <li key={c.hash} style={{ display: 'grid', gridTemplateColumns: '64px minmax(0, 1fr) auto', gap: 10, fontSize: 13 }}>
                <span style={{ ...mono, color: 'var(--claude)' }} title={c.hash}>{c.hash.slice(0, 7)}</span>
                <span style={{ overflowWrap: 'anywhere' }}>{c.subject}</span>
                <span style={muted}>{c.author} · há {agoText(c.at)}</span>
              </li>
            ))}
          </ol>
        </div>
      )}
      {g.commits.length > 0 && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <span style={{ fontSize: 12, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.06em' }}>Últimos commits</span>
          <ol
            aria-label="Últimos commits"
            tabIndex={0}
            className="scroll-list"
            style={{ ...listReset, display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 220, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
          >
            {g.commits.map((c) => (
              <li key={c.hash} style={{ display: 'grid', gridTemplateColumns: '64px minmax(0, 1fr) auto', gap: 10, fontSize: 13 }}>
                <span style={{ ...mono, color: 'var(--text-2)' }} title={c.hash}>{c.hash.slice(0, 7)}</span>
                <span style={{ overflowWrap: 'anywhere' }}>{c.subject}</span>
                <span style={muted}>{c.author} · há {agoText(c.at)}</span>
              </li>
            ))}
          </ol>
        </div>
      )}
    </Section>
  )
}

function duration(start: string, end: string) {
  const min = Math.max(0, Math.round((Date.parse(end) - Date.parse(start)) / 60000))
  return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${min % 60} min`
}

function Sessions({ sessions }: { sessions: WorktreeSessionDetail[] }) {
  return (
    <Section title="Sessões" aside={plural(sessions.length, 'sessão', 'sessões')}>
      {sessions.length === 0 ? (
        <p style={{ ...muted, margin: 0 }}>Nenhum agente trabalhou aqui ainda.</p>
      ) : (
        <div className="scroll-list" tabIndex={0} style={{ overflow: 'auto', maxHeight: 320, overscrollBehavior: 'contain', paddingRight: 4 }}>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
            <thead style={{ position: 'sticky', top: 0, background: 'var(--surface)', zIndex: 1 }}>
              <tr style={{ color: 'var(--text-2)' }}>
                <th scope="col" style={cell}>Agente</th>
                <th scope="col" style={cell}>Estado</th>
                <th scope="col" style={cell}>Card</th>
                <th scope="col" style={cell}>Início</th>
                <th scope="col" style={cell}>Duração</th>
                <th scope="col" style={num}>Tokens</th>
                <th scope="col" style={num}>Custo</th>
              </tr>
            </thead>
            <tbody>
              {sessions.map((s) => (
                <tr key={s.id} style={{ borderTop: '1px solid var(--border)' }}>
                  <td style={cell}><AgentSwatch agent={s.agent} /></td>
                  <td style={{ ...cell, whiteSpace: 'normal' }}><SessionStatus s={s} /></td>
                  <td style={{ ...cell, whiteSpace: 'normal', minWidth: 140 }}>{s.card ? <CardLink c={s.card} /> : <span style={muted}>sem card</span>}</td>
                  <td style={{ ...cell, whiteSpace: 'normal' }}>{new Date(s.started_at).toLocaleString('pt-BR', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })}</td>
                  <td style={cell}>{duration(s.started_at, s.ended_at ?? s.last_event_at)}</td>
                  <td style={num}><Tokens n={s.usage.input + s.usage.output + s.usage.cache_write + s.usage.cache_read} /></td>
                  <td style={num}><Money usd={s.usage.cost_usd} unpriced={s.unpriced} /><Credits credits={s.usage.credits} /></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  )
}

const pad = (n: number) => String(n).padStart(2, '0')

type DetailTab = 'all' | 'git' | 'sessions' | 'resources'

function Body({ d }: { d: WorktreeDetail }) {
  const withP = useWithProject()
  const navigate = useNavigate()
  const w = d.worktree
  const name = baseName(w.path)
  const live = d.sessions.filter((s) => s.live)
  const [tab, setTab] = useState<DetailTab>('all')
  const [copied, setCopied] = useState(false)

  const openTerm = useMutation({
    mutationFn: () => post<{ id: string }>('/api/terminals', {
      dir: w.path,
      card_key: d.cards[0]?.key,
      resume_key: d.cards[0]?.key,
    }),
    onSuccess: (t) => navigate(withP(`/terminals?id=${encodeURIComponent(t.id)}`)),
  })

  const copyCd = async () => {
    try {
      await navigator.clipboard?.writeText(`cd ${w.path}`)
      setCopied(true)
      setTimeout(() => setCopied(false), 1600)
    } catch {
      // noop
    }
  }

  const showGit = tab === 'all' || tab === 'git'
  const showSessions = tab === 'all' || tab === 'sessions'
  const showResources = tab === 'all' || tab === 'resources'

  return (
    <div style={{ maxWidth: 1180, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 18 }}>
      <nav aria-label="Trilha" style={muted}>
        <Link to={withP('/worktrees')}>Worktrees</Link> <span aria-hidden="true">/</span> <span>{d.project.name}</span> <span aria-hidden="true">/</span> <span>{name}</span>
      </nav>
      <header style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10 }}>
            <h1 style={{ ...mono, fontSize: 26, fontWeight: 600, letterSpacing: '-0.02em' }}>{name}</h1>
            <WorktreeTags w={w} reasons />
            {live.length > 0 && <span className="badge badge-live">{plural(live.length, 'agente ao vivo', 'agentes ao vivo')}</span>}
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={openTerm.isPending} onClick={() => openTerm.mutate()}>
              {openTerm.isPending ? 'Abrindo…' : 'Abrir terminal aqui'}
            </button>
            <button type="button" style={btn} onClick={copyCd}>
              {copied ? 'Copiado!' : 'Copiar cd'}
            </button>
          </div>
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px 18px', ...muted }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, color: 'var(--text)' }}>
            <BranchIcon />{w.detached || !w.branch ? 'HEAD destacado' : <span style={mono}>{w.branch}</span>}
          </span>
          <span>Projeto <span style={mono}>{d.project.name}</span></span>
          {w.head && <span>HEAD <span style={mono}>{w.head}</span></span>}
        </div>
        <span style={{ ...mono, fontSize: 12.5, color: 'var(--text-2)', overflowWrap: 'anywhere' }}>{w.path}</span>
        <ErrorLine error={openTerm.error} />
        <RemoveWorktree d={d} />
      </header>

      <div role="tablist" aria-label="Seções do worktree" style={{ display: 'flex', gap: 6, flexWrap: 'wrap', borderBottom: '1px solid var(--border)', paddingBottom: 8 }}>
        {([
          ['all', 'Tudo'],
          ['git', `Git & Alterações${d.git?.total_files ? ` (${d.git.total_files})` : ''}`],
          ['sessions', `Sessões & Atividade (${d.sessions.length})`],
          ['resources', `Recursos & Processos (${d.processes.length})`],
        ] as [DetailTab, string][]).map(([id, label]) => {
          const active = tab === id
          return (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setTab(id)}
              style={{
                minHeight: 32, padding: '0 12px', borderRadius: 8, font: 'inherit', fontSize: 12.5,
                fontWeight: active ? 600 : 400, cursor: 'pointer',
                background: active ? '#222836' : 'transparent',
                color: active ? '#fff' : 'var(--text-2)',
                border: `1px solid ${active ? '#4E6AA8' : 'transparent'}`,
              }}
            >
              {label}
            </button>
          )
        })}
      </div>

      <div style={{ display: 'flex', gap: 20, flexWrap: 'wrap', alignItems: 'flex-start' }}>
        <div style={{ flex: '3 1 560px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 16 }}>
          {showGit && d.git && <Git g={d.git} branch={w.branch} projectId={d.project.id} wtPath={w.path} />}
          {showSessions && <Sessions sessions={d.sessions} />}
          {showResources && w.resources && <Resources r={w.resources} procs={d.processes} />}
        </div>
        <div style={{ flex: '2 1 320px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <Section title="Cards do branch" aside={w.branch ? undefined : 'HEAD destacado'}>
            {d.cards.length === 0 ? (
              <p style={{ ...muted, margin: 0 }}>Nenhum card com este branch.</p>
            ) : (
              <ul
                aria-label="Cards do branch"
                tabIndex={0}
                className="scroll-list"
                style={{ ...listReset, display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 240, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
              >
                {d.cards.map((c) => (
                  <li key={c.key} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
                    <CardLink c={c} />
                    <StatusBadge column={c.column} />
                  </li>
                ))}
              </ul>
            )}
          </Section>
          {showSessions && (
            <Section title="Atividade recente">
              {d.events.length === 0 ? (
                <p style={{ ...muted, margin: 0 }}>Nenhum evento registrado aqui.</p>
              ) : (
                // Rolagem própria: a lista não estica a coluna; tabIndex deixa rolar pelo teclado.
                <ol
                  aria-label="Eventos recentes"
                  tabIndex={0}
                  className="scroll-list"
                  style={{ ...listReset, display: 'flex', flexDirection: 'column', gap: 10, maxHeight: 520, overflowY: 'auto', overscrollBehavior: 'contain', paddingRight: 6 }}
                >
                  {d.events.map((e) => {
                    const at = new Date(e.at)
                    return (
                      <li key={e.id} style={{ display: 'grid', gridTemplateColumns: '46px 1fr', gap: 10, fontSize: 13 }}>
                        <span style={{ ...mono, color: 'var(--text-2)' }}>{pad(at.getHours())}:{pad(at.getMinutes())}</span>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
                          {e.agent && <span style={{ color: 'var(--text-2)' }}><AgentSwatch agent={e.agent} /></span>}
                          <span style={{ ...mono, fontSize: 12.5, overflowWrap: 'anywhere' }}>{e.text}</span>
                        </div>
                      </li>
                    )
                  })}
                </ol>
              )}
            </Section>
          )}
        </div>
      </div>
    </div>
  )
}

export function WorktreeDetailPage() {
  const withP = useWithProject()
  const [params] = useSearchParams()
  const project = params.get('project') ?? ''
  const path = params.get('path') ?? ''
  const q = useWorktreeDetail(project, path)
  if (!project || !path || (q.error instanceof ApiError && (q.error.status === 404 || q.error.status === 400))) {
    return (
      <section style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <h1 style={{ fontSize: 24 }}>Worktree não encontrado</h1>
        <p style={muted}>
          {path ? <><span style={mono}>{path}</span> não está na lista de worktrees do projeto. </> : null}
          <Link to={withP('/worktrees')}>Voltar aos worktrees</Link>
        </p>
      </section>
    )
  }
  if (q.isPending) return <p className="placeholder">Carregando…</p>
  if (q.error || !q.data) return <ErrorLine error={q.error ?? new Error('Não foi possível carregar o worktree.')} />
  return <Body d={q.data} />
}
