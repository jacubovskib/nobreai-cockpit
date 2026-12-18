import { Preview } from './personas/Personas'
import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, patch, post } from '../api/client'
import { useCard, useCompanies, useLimits, useProjects, useRefreshCards, useSettings } from '../api/queries'
import { companyOfProject } from '../app/companyPolicy'
import { agentInfo } from '../ui/agents'
import { Credits, Money } from '../ui/Money'
import { ReadinessPips } from '../ui/ReadinessPips'
import { StatusBadge } from '../ui/StatusBadge'
import { formatTokens } from '../ui/Tokens'
import { WorktreeTag } from '../ui/WorktreeTag'
import { COLUMNS, cardMarks, manualLabel, minutesSince, plural } from './boardModel'
import { AccountSwitchBanner } from './terminals/AccountSwitchBanner'
import { BlockedBy } from './card/BlockedBy'
import { CardBrainSection } from './card/CardBrainSection'
import { CardTerminal } from './card/CardTerminal'
import { ContinuePanel } from './card/ContinuePanel'
import { Decisions } from './card/Decisions'
import { EpicChildren } from './card/EpicChildren'
import { Files } from './card/Files'
import { Goal } from './card/Goal'
import { Hierarchy } from './card/Hierarchy'
import { LimitPanel } from './card/LimitPanel'
import { Plan } from './card/Plan'
import { Questions } from './card/Questions'
import { ArchiveDialog, DeleteDialog } from './card/RemoveDialogs'
import { ReadinessPanel } from './card/ReadinessPanel'
import { ResumePreview } from './card/ResumePreview'
import { Sessions } from './card/Sessions'
import { TeamSummaryPanel } from './card/TeamSummaryPanel'
import { Todos } from './card/Todos'
import { WhereStopped } from './card/WhereStopped'
import { CardContext } from './context/ContextSessions'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from './card/shared'
import { displayName, familyIds, isGroup, useWithProject } from '../app/project'

type SubTab = 'resumo' | 'decisoes' | 'sessoes' | 'arquivos'

const fieldLabel: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 5, fontSize: 11.5, fontWeight: 500, color: 'var(--text-2)',
}
const fieldControl: React.CSSProperties = {
  ...input, width: '100%', minHeight: 34, fontSize: 13, background: '#0F1116', border: '1px solid #262B36', borderRadius: 7,
}
const sectionHeading: React.CSSProperties = {
  fontSize: 11, fontWeight: 600, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.07em', margin: 0,
}
const tabCountPill: React.CSSProperties = {
  display: 'inline-flex', alignItems: 'center', padding: '1px 6px', borderRadius: 999,
  background: '#0F1116', border: '1px solid var(--border)', fontSize: 11, color: 'var(--text-2)',
}

function CopyCliButton({ cardKey }: { cardKey: string }) {
  const [copied, setCopied] = useState(false)
  const cmd = `nobre resume ${cardKey}`
  return (
    <button
      type="button"
      style={{ ...btn, minHeight: 32, padding: '0 10px', fontSize: 12 }}
      title={`Copiar "${cmd}"`}
      onClick={async () => {
        try {
          await navigator.clipboard?.writeText(cmd)
          setCopied(true)
          setTimeout(() => setCopied(false), 1600)
        } catch {
          // noop
        }
      }}
    >
      <span className="mono">{copied ? 'Copiado!' : cmd}</span>
    </button>
  )
}

// Card arquivado não aceita escrita: o fieldset desabilita de uma vez os
// controles de dentro. Fica sempre montado, para arquivar não zerar rascunhos.
function Lock({ locked, children }: { locked: boolean; children: React.ReactNode }) {
  return <fieldset disabled={locked} style={{ display: 'contents' }}>{children}</fieldset>
}

export function CardPage() {
  const withP = useWithProject()
  const { key = '' } = useParams()
  const { hash } = useLocation()
  const qc = useQueryClient()
  const card = useCard(key)
  const settings = useSettings()
  const limits = useLimits()
  const projects = useProjects()
  const companies = useCompanies()
  const [preview, setPreview] = useState(false)
  const [focusTerminal, setFocusTerminal] = useState('')
  const [launcherOpen, setLauncherOpen] = useState(() => hash === '#cont-t')
  const [readinessOpen, setReadinessOpen] = useState(false)
  const [subTab, setSubTab] = useState<SubTab>('resumo')
  const [editingTitle, setEditingTitle] = useState(false)
  const [titleDraft, setTitleDraft] = useState('')
  const [assigneeDraft, setAssigneeDraft] = useState('')
  const [removal, setRemoval] = useState<'archive' | 'delete' | null>(null)
  const navigate = useNavigate()
  const refreshCards = useRefreshCards()

  const invalidateCard = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['card', key] }),
    qc.invalidateQueries({ queryKey: ['cards'] }),
  ])

  const approve = useMutation({
    mutationFn: () => patch(`/api/cards/${key}`, { column: 'concluido' }),
    onSuccess: invalidateCard,
  })
  const move = useMutation({
    mutationFn: (projectId: number) => patch(`/api/cards/${key}`, { project_id: projectId }),
    onSuccess: invalidateCard,
  })
  const updateField = useMutation({
    mutationFn: (body: Record<string, unknown>) => patch(`/api/cards/${key}`, body),
    onSuccess: () => {
      setEditingTitle(false)
      invalidateCard()
    },
  })

  const restore = useMutation({
    mutationFn: () => post(`/api/cards/${key}/restore`),
    onSuccess: refreshCards,
  })

  // Âncora na URL (ex.: #cont-t, vinda de "Continuar" no board): abre o painel de execução e rola até ele.
  const loaded = !!card.data
  useEffect(() => {
    if (hash === '#cont-t') setLauncherOpen(true)
    if (loaded && hash.length > 1) {
      setTimeout(() => document.getElementById(hash.slice(1))?.scrollIntoView?.({ block: 'start' }), 0)
    }
  }, [loaded, hash])

  useEffect(() => {
    if (card.data) {
      setTitleDraft(card.data.title)
      setAssigneeDraft(card.data.assignee ?? '')
    }
  }, [card.data?.key, card.data?.title, card.data?.assignee])

  if (card.isLoading) return <p className="placeholder">Carregando…</p>
  if (card.error instanceof ApiError && card.error.status === 404) {
    return (
      <section>
        <h1 style={{ fontSize: 24 }}>Card não encontrado</h1>
        <p style={muted}>Nenhum card com a chave {key}. <Link to={withP('/board')}>Voltar ao board</Link></p>
      </section>
    )
  }
  if (card.error || !card.data) return <ErrorLine error={card.error ?? new Error('Não foi possível carregar o card.')} />

  const c = card.data
  const archived = !!c.archived_at
  const currency = settings.data?.currency
  const rate = settings.data?.brl_rate
  const project = projects.data?.find((p) => p.id === c.project_id)
  const family = project ? familyIds(projects.data ?? [], project.parent_id ?? project.id) : []
  const agents = new Set(c.sessions.map((s) => s.agent)).size
  const lastAgent = [...c.sessions].sort((a, b) => Date.parse(b.last_event_at) - Date.parse(a.last_event_at))[0]?.agent
  const t = c.totals
  const tokens = t.input + t.output + t.cache_write + t.cache_read
  // Sessão dona cujo processo sumiu (carência antes de encerrar): não é viva.
  const stale = c.live ? undefined : c.sessions.find((s) => s.card_id === c.id && !s.ended_at && s.pid_dead_at)
  // Worktree da sessão viva ou, sem ela, da sessão mais recente do card que tinha um.
  const where = c.live?.worktree ? c.live : [...c.sessions].filter((s) => s.worktree).sort((a, b) => Date.parse(b.last_event_at) - Date.parse(a.last_event_at))[0]

  const openQuestions = (c.content?.questions ?? []).filter((q) => !q.answer)
  const decisionsCount = c.content?.decisions?.length ?? 0
  const filesCount = (c.content?.files?.length ?? 0) + (c.touched_files?.length ?? 0)
  const sessionsCount = c.sessions.length

  const saveTitle = () => {
    const trimmed = titleDraft.trim()
    if (!trimmed || trimmed === c.title) {
      setEditingTitle(false)
      setTitleDraft(c.title)
      return
    }
    updateField.mutate({ title: trimmed })
  }

  const saveAssignee = () => {
    const next = assigneeDraft.trim()
    if (next !== (c.assignee ?? '')) updateField.mutate({ assignee: next })
  }

  return (
    <div style={{ maxWidth: 1280, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 16 }}>
      <nav aria-label="Trilha" style={{ ...muted, fontSize: 13 }}>
        <Link to={withP('/board')}>Board</Link> <span aria-hidden="true">/</span> <span className="mono">{c.key}</span>
      </nav>

      {/* Header limpo com título editável inline */}
      <header style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap', justifyContent: 'space-between' }}>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <span className="mono" style={muted}>{c.team_key ?? c.key}</span>
            {c.team_key && <span style={{ ...muted, opacity: 0.7 }}>· {c.key}</span>}
            {c.team_key && <span className="badge">do time</span>}
            <StatusBadge column={c.column} live={!!c.live} manual={c.manual} />
            {c.manual && c.assignee && <span style={muted}>{manualLabel(c.assignee)}</span>}
            {cardMarks(c, c.readiness.ready).map((m) => <span key={m} className="badge">{m}</span>)}
            {c.branch_merged_at && c.column !== 'concluido' && <span className="badge">branch integrada</span>}
            {c.live && <span style={muted}>{agentInfo(c.live.agent).name} ao vivo</span>}
            {stale && <span style={{ color: 'var(--warn)' }}>{agentInfo(stale.agent).name} · processo encerrado há {minutesSince(stale.pid_dead_at)} min</span>}
          </div>
          {!archived && (
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {c.column === 'revisao' && (
                <button type="button" style={btnPrimary} disabled={approve.isPending} onClick={() => approve.mutate()}>
                  Aprovar e concluir
                </button>
              )}
              <button type="button" style={btn} onClick={() => setRemoval('archive')}>Arquivar</button>
              <button type="button" style={{ ...btn, color: 'var(--err)' }} onClick={() => setRemoval('delete')}>Excluir</button>
            </div>
          )}
        </div>

        {archived && (
          <div role="status" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10, padding: '10px 14px', borderRadius: 10, background: '#1E1A12', border: '1px solid #4A3B17' }}>
            <strong style={{ color: 'var(--warn)' }}>Este card está arquivado</strong>
            <button type="button" style={btnPrimary} disabled={restore.isPending} onClick={() => restore.mutate()}>Restaurar</button>
          </div>
        )}

        <Lock locked={archived}>
          {editingTitle ? (
            <form
              onSubmit={(e) => { e.preventDefault(); saveTitle() }}
              style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}
            >
              <input
                aria-label="Editar título do card"
                value={titleDraft}
                onChange={(e) => setTitleDraft(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Escape') { setEditingTitle(false); setTitleDraft(c.title) } }}
                autoFocus
                style={{ ...input, flex: '1 1 320px', fontSize: 20, fontWeight: 600, minHeight: 42 }}
              />
              <button type="submit" style={btnPrimary} disabled={updateField.isPending}>Salvar</button>
              <button type="button" style={btn} onClick={() => { setEditingTitle(false); setTitleDraft(c.title) }}>Cancelar</button>
            </form>
          ) : (
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 10, flexWrap: 'wrap' }}>
              <h1 style={{ fontSize: 25, fontWeight: 600, letterSpacing: '-0.02em' }}>{c.title}</h1>
              <button
                type="button"
                aria-label="Editar título"
                onClick={() => setEditingTitle(true)}
                style={{ background: 'none', border: 0, color: 'var(--text-2)', font: 'inherit', fontSize: 12, cursor: 'pointer', padding: '2px 6px' }}
              >
                Editar
              </button>
            </div>
          )}
        </Lock>

        <ErrorLine error={approve.error ?? move.error ?? updateField.error ?? restore.error} />
        {!archived && <AccountSwitchBanner cardKey={c.key} />}
      </header>
      {settings.data?.orchestration && <Preview key={c.key} card={c.key} project={c.project_id} />}

      {/* Barra de ações rápidas do agente (sob demanda) */}
      <div
        style={{
          display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10,
          padding: '10px 14px', borderRadius: 10, background: 'var(--surface)', border: '1px solid var(--border)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          {!archived && (
            <button
              type="button"
              style={launcherOpen ? btn : btnPrimary}
              aria-expanded={launcherOpen}
              onClick={() => setLauncherOpen((v) => !v)}
            >
              {launcherOpen ? 'Fechar painel de execução' : `▶ Continuar com ${lastAgent ? agentInfo(lastAgent).name : 'agente'}`}
            </button>
          )}
          {!archived && <CopyCliButton cardKey={c.key} />}
          <button
            type="button"
            style={{ ...btn, minHeight: 32, padding: '0 10px', fontSize: 12 }}
            onClick={() => setPreview(!preview)}
          >
            {preview ? 'Ocultar pacote' : 'Ver o pacote de retomada'}
          </button>
        </div>

        {c.type !== 'epico' && (
          <button
            type="button"
            aria-expanded={readinessOpen}
            onClick={() => setReadinessOpen((v) => !v)}
            style={{
              display: 'inline-flex', alignItems: 'center', gap: 8, minHeight: 32, padding: '0 10px',
              borderRadius: 999, border: '1px solid var(--border)', background: '#0F1116', color: 'var(--text)',
              font: 'inherit', fontSize: 12, cursor: 'pointer',
            }}
          >
            <ReadinessPips met={c.readiness.met} total={c.readiness.total} />
            <span>Handoff</span>
            <span>{c.readiness.met} de {c.readiness.total}</span>
            <span aria-hidden="true" style={{ color: 'var(--text-2)' }}>{readinessOpen ? '▴' : '▾'}</span>
          </button>
        )}
      </div>

      {launcherOpen && !archived && (
        <ContinuePanel cardKey={c.key} enabled onTerminal={setFocusTerminal} lastAgent={lastAgent} company={companyOfProject(project, companies.data ?? [])} />
      )}
      {readinessOpen && c.type !== 'epico' && (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: 14 }}>
          <ReadinessPanel readiness={c.readiness} />
          <LimitPanel card={c} limits={limits.data ?? []} currency={currency} rate={rate} />
        </div>
      )}
      {preview && <ResumePreview cardKey={c.key} />}

      {openQuestions.length > 0 && !archived && (
        <div
          role="status"
          style={{
            display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10,
            padding: '10px 14px', borderRadius: 10, background: '#1E1A12', border: '1px solid #4A3B17', fontSize: 13,
          }}
        >
          <span>
            <strong style={{ color: 'var(--warn)' }}>{plural(openQuestions.length, 'pergunta em aberto', 'perguntas em aberto')}</strong>{' '}
            aguardando sua resposta para o próximo agente continuar.
          </span>
          <a
            href="#perg-t"
            onClick={() => setSubTab('resumo')}
            style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12, textDecoration: 'none' }}
          >
            Ir para perguntas
          </a>
        </div>
      )}

      {/* Grid Linear/Jira Clean: Conteúdo principal (70%) + Detalhes (30%) */}
      <div style={{ display: 'flex', gap: 20, flexWrap: 'wrap', alignItems: 'flex-start' }}>
        <div style={{ flex: '2 1 560px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Lock locked={archived}>
            <TeamSummaryPanel card={c} />
            {c.type === 'epico' && <EpicChildren card={c} />}
          </Lock>
          <CardTerminal cardKey={c.key} focusId={focusTerminal} />
          <Lock locked={archived}>
            <WhereStopped card={c} />
          </Lock>

          <div role="tablist" aria-label="Abas do card" style={{ display: 'flex', gap: 6, flexWrap: 'wrap', borderBottom: '1px solid var(--border)', paddingBottom: 8 }}>
            {([
              { id: 'resumo', label: 'Plano & Escopo' },
              { id: 'decisoes', label: 'Decisões', count: decisionsCount },
              { id: 'sessoes', label: 'Sessões & Contexto', count: sessionsCount },
              { id: 'arquivos', label: 'Arquivos', count: filesCount },
            ] as { id: SubTab; label: string; count?: number }[]).map((tb) => {
              const active = subTab === tb.id
              return (
                <button
                  key={tb.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setSubTab(tb.id)}
                  style={{
                    display: 'inline-flex', alignItems: 'center', gap: 7, minHeight: 32, padding: '0 12px',
                    borderRadius: 8, font: 'inherit', fontSize: 12.5, fontWeight: active ? 600 : 400, cursor: 'pointer',
                    background: active ? '#222836' : 'transparent',
                    color: active ? '#fff' : 'var(--text-2)',
                    border: `1px solid ${active ? '#4E6AA8' : 'transparent'}`,
                  }}
                >
                  {tb.label}
                  {tb.count != null && tb.count > 0 && <span className="mono" style={tabCountPill}>{tb.count}</span>}
                </button>
              )
            })}
          </div>

          {subTab === 'resumo' && (
            <Lock locked={archived}>
              <Goal card={c} />
              <Plan card={c} />
              <Todos card={c} />
              <Questions card={c} />
              <CardBrainSection card={c} />
            </Lock>
          )}
          {subTab === 'decisoes' && <Decisions card={c} />}
          {subTab === 'sessoes' && (
            <>
              <Lock locked={archived}>
                <CardContext card={c} />
              </Lock>
              <Sessions card={c} currency={currency} rate={rate} />
            </>
          )}
          {subTab === 'arquivos' && <Files card={c} />}
        </div>

        {/* Lateral direita: Formulário de Detalhes estilo Jira */}
        <Lock locked={archived}>
          <aside aria-label="Detalhes do card" style={{ flex: '1 1 320px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 14 }}>
            <section aria-labelledby="detalhes-card-t" style={{ ...panel, gap: 16, padding: 16 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                <h2 id="detalhes-card-t" style={h2}>Detalhes</h2>
                <span className="mono" style={{ fontSize: 11.5, color: 'var(--text-2)' }}>{c.key}</span>
              </div>

              {/* Bloco 1: Status, Pessoa & Prazo */}
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                <h3 style={sectionHeading}>Status e atribuição</h3>
                <label style={fieldLabel}>
                  Coluna
                  <select
                    aria-label="Coluna do card"
                    value={c.column}
                    disabled={updateField.isPending}
                    onChange={(e) => updateField.mutate({ column: e.target.value })}
                    style={fieldControl}
                  >
                    {COLUMNS.map((col) => <option key={col.id} value={col.id}>{col.label}</option>)}
                  </select>
                </label>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 10 }}>
                  <label style={fieldLabel}>
                    Pessoa
                    <input
                      aria-label="Pessoa responsável"
                      value={assigneeDraft}
                      disabled={updateField.isPending}
                      onChange={(e) => setAssigneeDraft(e.target.value)}
                      onBlur={saveAssignee}
                      onKeyDown={(e) => { if (e.key === 'Enter') saveAssignee() }}
                      placeholder="Sem responsável"
                      style={fieldControl}
                    />
                  </label>
                  <label style={fieldLabel}>
                    Prazo
                    <input
                      aria-label="Prazo do card"
                      type="date"
                      value={c.due_at ?? ''}
                      disabled={updateField.isPending}
                      onChange={(e) => updateField.mutate({ due_at: e.target.value })}
                      style={fieldControl}
                    />
                  </label>
                </div>
              </div>

              {/* Bloco 2: Classificação & Dependências */}
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 12, borderTop: '1px solid var(--border)' }}>
                <h3 style={sectionHeading}>Classificação</h3>
                <Hierarchy key={`${c.key}:${c.type}:${c.parent_key}:${c.priority}:${(c.labels ?? []).join(',')}:${c.points}`} card={c} />
                <div style={{ paddingTop: 8, borderTop: '1px solid #1E222C' }}>
                  <BlockedBy key={`${c.key}:${c.blocked_by}`} card={c} />
                </div>
              </div>

              {/* Bloco 3: Repositório, Branch & Métricas */}
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 12, borderTop: '1px solid var(--border)', fontSize: 12.5 }}>
                <h3 style={sectionHeading}>Contexto técnico</h3>
                {project && family.length > 1 ? (
                  <label style={fieldLabel}>
                    Projeto
                    <select style={fieldControl} value={project.id} disabled={move.isPending} onChange={(e) => move.mutate(Number(e.target.value))}>
                      {family.map((id) => {
                        const p = projects.data?.find((x) => x.id === id)
                        return p && (!isGroup(p) || p.path !== '') && <option key={id} value={id}>{displayName(p, projects.data ?? [])}</option>
                      })}
                    </select>
                  </label>
                ) : project && (
                  <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                    <span style={muted}>Repositório</span>
                    <span className="mono" style={{ color: 'var(--text)' }}>{project.name}</span>
                  </div>
                )}
                {c.branch && (
                  <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                    <span style={muted}>Branch</span>
                    <span className="mono" style={{ color: 'var(--text)', overflowWrap: 'anywhere', textAlign: 'right' }}>{c.branch}</span>
                  </div>
                )}
                {where && (
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                    <span style={muted}>Worktree</span>
                    <WorktreeTag path={where.worktree} linked={where.worktree_linked} />
                  </div>
                )}
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8, paddingTop: 6, borderTop: '1px solid #1E222C' }}>
                  <span style={muted}>{plural(c.sessions.length, 'sessão', 'sessões')} · {plural(agents, 'agente', 'agentes')}</span>
                  <span className="mono" style={muted}>{formatTokens(tokens)} tokens</span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
                  <span style={muted}>Total do card</span>
                  <strong style={{ color: 'var(--text)' }}>
                    <Money usd={t.cost_usd} unpriced={t.unpriced} currency={currency} rate={rate} /><Credits credits={t.credits} />
                  </strong>
                </div>
              </div>
            </section>
          </aside>
        </Lock>
      </div>

      {removal === 'archive' && <ArchiveDialog card={c} onClose={() => setRemoval(null)} onDone={() => setRemoval(null)} />}
      {removal === 'delete' && <DeleteDialog card={c} onClose={() => setRemoval(null)} onDone={() => navigate(withP('/board'))} />}
    </div>
  )
}
