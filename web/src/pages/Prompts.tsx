import { useEffect, useMemo, useState, type CSSProperties } from 'react'
import { useProjects, usePrompts } from '../api/queries'
import type { Prompt } from '../api/types'
import { useProjectFilter } from '../app/project'
import { agentInfo } from '../ui/agents'
import { btnPrimary, input, muted, panel } from './card/shared'
import { Pagination } from './prompts/Pagination'
import { PromptDrawer, blankDraft, fromPrompt, slugify, type Draft } from './prompts/PromptDrawer'
import { PromptHistoryTab } from './prompts/PromptHistoryTab'

export { slugify }

const ALL = 'Todos'
type TabId = 'library' | 'history'

const chip = (on: boolean): CSSProperties => ({
  minHeight: 34,
  padding: '0 12px',
  borderRadius: 999,
  font: 'inherit',
  fontSize: 12.5,
  cursor: 'pointer',
  background: on ? '#2A2F3A' : 'transparent',
  color: on ? '#fff' : '#C3C8D2',
  border: `1px solid ${on ? '#4A505D' : '#2E333E'}`,
})

const tabCountPill: CSSProperties = {
  fontSize: 11,
  padding: '1px 7px',
  borderRadius: 999,
  background: 'var(--bg)',
  border: '1px solid var(--border)',
  color: 'var(--text-2)',
}

function usedLabel(p: Prompt) {
  const n = `${p.uses} ${p.uses === 1 ? 'uso' : 'usos'}`
  return p.last_used_at
    ? `${n} · último ${new Date(p.last_used_at).toLocaleDateString('pt-BR', { day: 'numeric', month: 'short' })}`
    : n
}

export function Prompts() {
  const prompts = usePrompts()
  const projects = useProjects().data ?? []
  const { ids, project: chosen } = useProjectFilter()
  const [tab, setTab] = useState<TabId>('library')
  const [q, setQ] = useState('')
  const [tag, setTag] = useState(ALL)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(12)
  const [historyTotal, setHistoryTotal] = useState<number | null>(null)
  const [sel, setSel] = useState<string | null>(null)
  const [draft, setDraft] = useState<{ n: number; d: Draft; fromHistory?: boolean } | null>(null)
  const [notice, setNotice] = useState('')

  // Com projeto escolhido: prompts globais (project_id null) e os do projeto (e pai).
  const all = prompts.data ?? []
  const scope = useMemo(() => (ids === null ? null : chosen?.parent_id != null ? [...ids, chosen.parent_id] : ids), [ids, chosen])
  const list = useMemo(() => all.filter((p) => scope === null || p.project_id === null || scope.includes(p.project_id)), [all, scope])
  const existingTags = useMemo(() => Array.from(new Set(list.map((p) => p.tag).filter(Boolean))), [list])
  const tags = useMemo(() => [ALL, ...existingTags], [existingTags])

  const term = q.trim().toLowerCase()
  const shown = useMemo(
    () => list.filter((p) => (tag === ALL || p.tag === tag) && (!term || `${p.name} ${p.slug} ${p.description} ${p.body}`.toLowerCase().includes(term))),
    [list, tag, term],
  )

  const totalPages = Math.max(1, Math.ceil(shown.length / pageSize))
  const safePage = Math.min(page, totalPages)
  const pagedPrompts = useMemo(
    () => shown.slice((safePage - 1) * pageSize, safePage * pageSize),
    [shown, safePage, pageSize],
  )

  useEffect(() => {
    setPage(1)
  }, [q, tag, scope, pageSize])

  const projectById = useMemo(() => new Map(projects.map((p) => [p.id, p])), [projects])
  const current = draft ? null : (list.find((p) => p.slug === sel) ?? null)

  const openNewDraft = (d: Draft, fromHistory = false) => {
    setSel(null)
    setDraft((prev) => ({ n: (prev?.n ?? 0) + 1, d, fromHistory }))
  }

  const closeDrawer = () => {
    setDraft(null)
    setSel(null)
  }

  const flashNotice = (msg: string) => {
    setNotice(msg)
    setTimeout(() => setNotice((cur) => (cur === msg ? '' : cur)), 3200)
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 18, maxWidth: 1180 }}>
      <header style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-end', justifyContent: 'space-between', gap: 16 }}>
        <div>
          <h1 style={{ fontSize: 26, fontWeight: 600, letterSpacing: '-0.02em' }}>Prompts</h1>
          <p style={{ ...muted, margin: '4px 0 0' }}>
            Biblioteca de prompts reutilizáveis e histórico do que foi enviado nas sessões.
          </p>
        </div>
        <button
          type="button"
          style={{ ...btnPrimary, background: '#E8EAEE', color: '#0E1014', fontWeight: 600 }}
          onClick={() => openNewDraft(blankDraft())}
        >
          Novo prompt
        </button>
      </header>

      <div
        role="tablist"
        aria-label="Seções de prompts"
        style={{ display: 'flex', gap: 6, flexWrap: 'wrap', borderBottom: '1px solid var(--border)', paddingBottom: 10 }}
      >
        {([
          { id: 'library', label: 'Prompts cadastrados', count: list.length },
          { id: 'history', label: 'Histórico', count: historyTotal },
        ] as { id: TabId; label: string; count: number | null }[]).map((tb) => {
          const active = tab === tb.id
          return (
            <button
              key={tb.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setTab(tb.id)}
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 8,
                minHeight: 36,
                padding: '0 14px',
                borderRadius: 8,
                font: 'inherit',
                fontSize: 13,
                fontWeight: active ? 600 : 400,
                cursor: 'pointer',
                background: active ? '#222836' : 'transparent',
                color: active ? '#fff' : 'var(--text-2)',
                border: `1px solid ${active ? '#4E6AA8' : 'transparent'}`,
              }}
            >
              {tb.label}
              {tb.count != null && <span className="mono" style={tabCountPill}>{tb.count}</span>}
            </button>
          )
        })}
      </div>

      {notice && (
        <div
          role="status"
          style={{
            padding: '10px 14px',
            borderRadius: 10,
            background: '#132217',
            border: '1px solid #24502C',
            color: '#9BE3A6',
            fontSize: 13,
          }}
        >
          {notice}
        </div>
      )}

      {tab === 'library' && (
        <section aria-label="Biblioteca de prompts" style={{ ...panel, gap: 14 }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
            <div role="group" aria-label="Filtrar por tag" style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
              {tags.map((t) => (
                <button key={t} type="button" aria-pressed={tag === t} onClick={() => setTag(t)} style={chip(tag === t)}>
                  {t}
                </button>
              ))}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <label htmlFor="busca-p" style={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' }}>
                Buscar prompts
              </label>
              <input
                id="busca-p"
                type="search"
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Buscar prompt…"
                style={{ ...input, minHeight: 38, minWidth: 230 }}
              />
            </div>
          </div>

          {prompts.isError && (
            <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>
              Não foi possível carregar os prompts.
            </p>
          )}

          <div className="scroll-list prompt-scroll-box" aria-label="Lista de prompts cadastrados">
            {prompts.isPending && !prompts.isError && <p className="placeholder" style={{ margin: 0 }}>Carregando…</p>}
            {prompts.data && shown.length === 0 && <p className="placeholder" style={{ margin: 0 }}>Nenhum prompt encontrado.</p>}

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(310px, 1fr))', gap: 12 }}>
              {pagedPrompts.map((p) => {
                const on = !draft && sel === p.slug
                const project = p.project_id != null ? projectById.get(p.project_id) : null
                return (
                  <button
                    key={p.slug}
                    type="button"
                    aria-pressed={on}
                    className="prompt-card"
                    onClick={() => { setDraft(null); setSel(p.slug) }}
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'stretch',
                      gap: 8,
                      width: '100%',
                      padding: '14px 16px',
                      borderRadius: 10,
                      font: 'inherit',
                      color: 'var(--text)',
                      cursor: 'pointer',
                      textAlign: 'left',
                      background: on ? '#1D212A' : '#111318',
                      border: `1px solid ${on ? '#4E6AA8' : 'var(--border)'}`,
                    }}
                  >
                    <div style={{ display: 'flex', gap: 8, alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap' }}>
                      <strong style={{ fontSize: 14.5 }}>{p.name}</strong>
                      <span style={{ display: 'inline-flex', gap: 6, flexWrap: 'wrap' }}>
                        {p.is_default_handoff && <span className="badge">padrão no handoff</span>}
                        {project && <span className="badge" style={{ fontSize: 11 }}>{project.name}</span>}
                      </span>
                    </div>

                    {p.description && (
                      <span style={{ ...muted, fontSize: 12.5 }}>{p.description}</span>
                    )}

                    {p.body && (
                      <div
                        className="mono"
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          background: 'var(--bg)',
                          border: '1px solid #1E222C',
                          fontSize: 11.5,
                          color: '#B8C0CF',
                          whiteSpace: 'pre-wrap',
                          overflow: 'hidden',
                          display: '-webkit-box',
                          WebkitLineClamp: 3,
                          WebkitBoxOrient: 'vertical',
                        }}
                      >
                        {p.body}
                      </div>
                    )}

                    <div style={{ ...muted, display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap', fontSize: 12, marginTop: 'auto', paddingTop: 2 }}>
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                        <span className="mono">{p.slug}</span>
                        {p.tag && (
                          <span style={{ padding: '1px 7px', borderRadius: 999, border: '1px solid var(--border)', background: 'var(--surface)' }}>
                            {p.tag}
                          </span>
                        )}
                      </span>
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                        {p.agents && p.agents.length > 0 && (
                          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }} aria-label={`Agentes: ${p.agents.map((a) => agentInfo(a).name).join(', ')}`}>
                            {p.agents.map((a) => (
                              <span
                                key={a}
                                title={agentInfo(a).name}
                                style={{ width: 8, height: 8, borderRadius: 2, background: agentInfo(a).color }}
                              />
                            ))}
                          </span>
                        )}
                        <span>{usedLabel(p)}</span>
                      </span>
                    </div>
                  </button>
                )
              })}
            </div>
          </div>

          <Pagination
            page={safePage}
            pageSize={pageSize}
            total={shown.length}
            onPageChange={setPage}
            onPageSizeChange={(size) => { setPageSize(size); setPage(1) }}
            pageSizeOptions={[6, 12, 24, 48]}
            label="Paginação dos prompts"
            itemLabel="prompts"
          />
        </section>
      )}

      {tab === 'history' && (
        <PromptHistoryTab
          savedPrompts={all}
          onTotalChange={setHistoryTotal}
          onSaveAsPrompt={(text) =>
            openNewDraft(
              { ...blankDraft(), body: text, name: text.slice(0, 40), slug: slugify(text) },
              true,
            )
          }
        />
      )}

      {draft && (
        <PromptDrawer
          key={`new-${draft.n}`}
          initial={draft.d}
          isNew
          fromHistory={draft.fromHistory}
          existingTags={existingTags}
          onSaved={(p) => {
            closeDrawer()
            flashNotice(`Prompt "${p.name}" salvo na biblioteca.`)
          }}
          onDeleted={closeDrawer}
          onDuplicate={(d) => openNewDraft(d)}
          onClose={closeDrawer}
        />
      )}

      {!draft && current && (
        <PromptDrawer
          key={current.slug}
          initial={fromPrompt(current)}
          isNew={false}
          existingTags={existingTags}
          onSaved={(p) => {
            closeDrawer()
            flashNotice(`Prompt "${p.name}" atualizado.`)
          }}
          onDeleted={() => {
            closeDrawer()
            flashNotice('Prompt excluído.')
          }}
          onDuplicate={(d) => openNewDraft(d)}
          onClose={closeDrawer}
        />
      )}
    </div>
  )
}
