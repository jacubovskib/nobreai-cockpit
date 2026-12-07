import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, del, patch, post } from '../../api/client'
import { useCards, useProjects } from '../../api/queries'
import type { Prompt } from '../../api/types'
import { useProjectFilter } from '../../app/project'
import { agentInfo } from '../../ui/agents'
import { ErrorLine, btn, btnPrimary, h2, input, muted } from '../card/shared'
import { insertAt } from '../terminals/inputModel'
import { KNOWN_VARS, isKnownVar, splitVars, varName } from './highlight'
import { InsertBlock } from './InsertBlock'

export const AGENT_IDS = ['claude', 'codex', 'kiro', 'agy']

export interface Draft {
  name: string
  slug: string
  tag: string
  description: string
  body: string
  agents: string[]
  project_id: number | null
  is_default_handoff: boolean
}

export const blankDraft = (): Draft => ({
  name: '',
  slug: '',
  tag: '',
  description: '',
  body: '',
  agents: [...AGENT_IDS],
  project_id: null,
  is_default_handoff: false,
})

export const fromPrompt = (p: Prompt): Draft => ({
  name: p.name,
  slug: p.slug,
  tag: p.tag,
  description: p.description,
  body: p.body,
  agents: p.agents ?? [],
  project_id: p.project_id,
  is_default_handoff: p.is_default_handoff,
})

export function slugify(s: string) {
  const slug = s
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
    .replace(/-+$/, '')
  return slug || 'prompt'
}

const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 5, fontSize: 12.5, color: 'var(--text-2)' }
const groupBox: CSSProperties = {
  display: 'flex',
  flexDirection: 'column',
  gap: 12,
  padding: 14,
  borderRadius: 10,
  background: '#111318',
  border: '1px solid var(--border)',
}
const sectionLabel: CSSProperties = {
  fontSize: 11.5,
  fontWeight: 600,
  color: 'var(--text-2)',
  textTransform: 'uppercase',
  letterSpacing: '0.06em',
  margin: 0,
}

function useDebounced<T>(v: T, ms = 300) {
  const [d, setD] = useState(v)
  useEffect(() => {
    const t = setTimeout(() => setD(v), ms)
    return () => clearTimeout(t)
  }, [v, ms])
  return d
}

function Preview({ body, cardKey }: { body: string; cardKey: string }) {
  const debounced = useDebounced(body)
  const q = useQuery({
    queryKey: ['prompt-preview', cardKey, debounced],
    enabled: !!cardKey && debounced !== '',
    retry: false,
    queryFn: () => post<{ text: string }>('/api/prompts/render', { card: cardKey, body: debounced }),
  })
  if (!cardKey) return <p style={{ ...muted, margin: 0 }}>Escolha um card para ver a prévia.</p>
  if (!debounced) return <p style={{ ...muted, margin: 0 }}>Escreva o texto para ver a prévia.</p>
  const err = q.error
  const unknown = err instanceof ApiError && err.status === 422 ? ((err.body as { unknown?: string[] } | null)?.unknown ?? []) : null
  if (unknown) {
    return (
      <div>
        <p role="alert" style={{ margin: '0 0 8px', fontSize: 13, color: 'var(--err)' }}>
          Variável desconhecida: {unknown.map((u) => `{{${u}}}`).join(', ')}
        </p>
        <div style={{ whiteSpace: 'pre-wrap', fontSize: 13 }}>
          {splitVars(debounced).map((p, i) =>
            p.isVar && unknown.includes(varName(p.text)) && !isKnownVar(varName(p.text)) ? (
              <span key={i} style={{ color: 'var(--err)', textDecoration: 'underline wavy' }}>{p.text}</span>
            ) : (
              <span key={i}>{p.text}</span>
            ),
          )}
        </div>
      </div>
    )
  }
  if (err) return <ErrorLine error={err} />
  if (!q.data) return <p style={{ ...muted, margin: 0 }}>Renderizando…</p>
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
      <div style={{ whiteSpace: 'pre-wrap', fontSize: 13, lineHeight: 1.5 }}>{q.data.text}</div>
      {/\{\{\s*card\.pacote\s*\}\}/.test(debounced) && (
        <p style={{ ...muted, margin: 0, fontSize: 12 }}>
          Esta prévia é o texto do nobre prompt use, com o pacote. No Continuar, {'{{card.pacote}}'} fica vazio: o pacote chega no contexto da sessão nova (a prévia exata fica no painel Continuar do card).
        </p>
      )}
    </div>
  )
}

export function PromptDrawer({
  initial,
  isNew,
  fromHistory = false,
  existingTags,
  onSaved,
  onDeleted,
  onDuplicate,
  onClose,
}: {
  initial: Draft
  isNew: boolean
  fromHistory?: boolean
  existingTags: string[]
  onSaved: (prompt: Prompt) => void
  onDeleted: () => void
  onDuplicate: (d: Draft) => void
  onClose: () => void
}) {
  const qc = useQueryClient()
  const [d, setD] = useState<Draft>(initial)
  const [slugTouched, setSlugTouched] = useState(!isNew || initial.slug !== '')
  const [confirmDel, setConfirmDel] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const [copiedCmd, setCopiedCmd] = useState(false)
  const cards = useCards().data ?? []
  const projects = useProjects().data ?? []
  const { project: chosenProject } = useProjectFilter()
  const [cardKey, setCardKey] = useState('')
  const previewCard = cardKey || cards[0]?.key || ''
  const bodyRef = useRef<HTMLTextAreaElement>(null)
  const caret = useRef<number | null>(null)
  const set = (p: Partial<Draft>) => setD((x) => ({ ...x, ...p }))

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) onClose()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])

  const save = useMutation({
    mutationFn: () => (isNew ? post<Prompt>('/api/prompts', d) : patch<Prompt>(`/api/prompts/${initial.slug}`, d)),
    onSuccess: async (p) => {
      await qc.invalidateQueries({ queryKey: ['prompts'] })
      onSaved(p)
    },
  })

  const remove = useMutation({
    mutationFn: () => del(`/api/prompts/${initial.slug}`),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['prompts'] })
      onDeleted()
    },
  })

  const project = projects.find((p) => p.id === d.project_id)

  useEffect(() => {
    if (caret.current === null || !bodyRef.current) return
    bodyRef.current.focus()
    bodyRef.current.setSelectionRange(caret.current, caret.current)
    caret.current = null
  }, [d.body])

  const cursor = () => {
    const t = bodyRef.current
    return t ? { start: t.selectionStart, end: t.selectionEnd } : { start: d.body.length, end: d.body.length }
  }

  const backToText = () => {
    const t = bodyRef.current
    if (t) {
      const { start, end } = cursor()
      t.focus()
      t.setSelectionRange(start, end)
    }
  }

  const insertToken = (token: string) => {
    const { start, end } = cursor()
    const r = insertAt(d.body, start, end, token)
    caret.current = r.caret
    set({ body: r.text })
  }

  const insertBlock = (id: number) => insertToken(`{{bloco.${id}}}`)

  const cliCommand = `nobre prompt use ${d.slug || '<slug>'} --card ${previewCard || '<KEY>'}`
  const copyCli = async () => {
    try {
      await navigator.clipboard?.writeText(cliCommand)
      setCopiedCmd(true)
      setTimeout(() => setCopiedCmd(false), 1800)
    } catch {
      // clipboard indisponível em ambiente sem permissão
    }
  }

  const lineCount = d.body ? d.body.split('\n').length : 0

  return (
    <div
      className="prompt-drawer-backdrop"
      role="presentation"
      onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}
    >
      <aside
        role="dialog"
        aria-modal="true"
        aria-labelledby="ed-t"
        className={`prompt-drawer${expanded ? ' is-expanded' : ''}`}
      >
        <div className="prompt-drawer-handle" aria-hidden="true" />

        <header
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            padding: '10px 24px 12px',
            borderBottom: '1px solid var(--border)',
            flexShrink: 0,
            flexWrap: 'wrap',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', minWidth: 0 }}>
            <h2 id="ed-t" style={{ ...h2, fontSize: 16 }}>
              {isNew ? 'Novo prompt' : 'Editar prompt'}
            </h2>
            {fromHistory && (
              <span className="badge" style={{ borderColor: '#3B4D78', background: '#172034', color: '#C9DAFF' }}>
                Do histórico
              </span>
            )}
            {d.slug && (
              <span className="mono" style={{ fontSize: 12, padding: '2px 8px', borderRadius: 6, background: 'var(--bg)', border: '1px solid var(--border)', color: 'var(--text-2)' }}>
                {d.slug}
              </span>
            )}
            {d.is_default_handoff && <span className="badge">padrão no handoff</span>}
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <button
              type="button"
              style={{ ...btn, minHeight: 32, padding: '0 10px', fontSize: 12.5 }}
              onClick={() => setExpanded((v) => !v)}
            >
              {expanded ? 'Compactar' : 'Expandir'}
            </button>
            <button
              type="button"
              style={{ ...btn, minHeight: 32, padding: '0 10px', fontSize: 12.5 }}
              onClick={onClose}
            >
              Fechar
            </button>
          </div>
        </header>

        <div
          className="scroll-list"
          style={{
            flex: 1,
            minHeight: 0,
            overflowY: 'auto',
            padding: '18px 24px 20px',
          }}
        >
          <div className="prompt-editor-grid">
            {/* Coluna principal: identificação + texto do prompt */}
            <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
              <div style={groupBox}>
                <h3 style={sectionLabel}>Identificação</h3>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))', gap: 12 }}>
                  <label style={field}>
                    Nome
                    <input
                      style={{ ...input, minHeight: 38 }}
                      placeholder="Ex: Revisar PR antes do merge"
                      value={d.name}
                      onChange={(e) => set({ name: e.target.value, ...(isNew && !slugTouched ? { slug: slugify(e.target.value) } : {}) })}
                    />
                  </label>
                  <label style={field}>
                    Tag
                    <input
                      style={{ ...input, minHeight: 38 }}
                      list="prompt-existing-tags"
                      placeholder="Ex: Retomada, Revisão…"
                      value={d.tag}
                      onChange={(e) => set({ tag: e.target.value })}
                    />
                    <datalist id="prompt-existing-tags">
                      {existingTags.map((t) => <option key={t} value={t} />)}
                    </datalist>
                  </label>
                  <label style={field}>
                    Atalho no CLI
                    <input
                      style={{ ...input, minHeight: 38, fontFamily: 'var(--mono)', opacity: isNew ? 1 : 0.78 }}
                      value={d.slug}
                      readOnly={!isNew}
                      placeholder="meu-prompt"
                      onChange={(e) => { setSlugTouched(true); set({ slug: e.target.value }) }}
                    />
                  </label>
                </div>
                <label style={field}>
                  Descrição
                  <input
                    style={{ ...input, minHeight: 38 }}
                    placeholder="Resumo curto de quando usar este prompt"
                    value={d.description}
                    onChange={(e) => set({ description: e.target.value })}
                  />
                </label>
              </div>

              <div style={groupBox}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                  <label htmlFor="prompt-body-input" style={sectionLabel}>Texto</label>
                  <span style={{ ...muted, fontSize: 12 }}>
                    {lineCount} {lineCount === 1 ? 'linha' : 'linhas'} · {d.body.length} caracteres
                  </span>
                </div>

                <textarea
                  id="prompt-body-input"
                  ref={bodyRef}
                  style={{
                    ...input,
                    padding: '12px 14px',
                    minHeight: 190,
                    resize: 'vertical',
                    fontFamily: 'var(--mono)',
                    fontSize: 13,
                    lineHeight: 1.55,
                  }}
                  rows={8}
                  placeholder="Escreva o prompt aqui. Use variáveis do card ou insira blocos do Second Brain…"
                  value={d.body}
                  onChange={(e) => set({ body: e.target.value })}
                />

                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <InsertBlock
                    project={d.project_id ?? chosenProject?.id ?? null}
                    global={d.project_id === null}
                    onPick={insertBlock}
                    onClose={backToText}
                  />
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                    <span style={{ ...muted, fontSize: 12 }}>
                      Variáveis do card (clique para inserir na posição do cursor)
                    </span>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                      {KNOWN_VARS.map((v) => (
                        <button
                          key={v}
                          type="button"
                          title={`Inserir {{${v}}} no cursor`}
                          onClick={() => insertToken(`{{${v}}}`)}
                          style={{
                            minHeight: 30,
                            padding: '0 9px',
                            borderRadius: 6,
                            border: '1px solid #2E333E',
                            background: '#0F1116',
                            color: '#C9D4E6',
                            fontFamily: 'var(--mono)',
                            fontSize: 12,
                            cursor: 'pointer',
                          }}
                        >
                          {`{{${v}}}`}
                        </button>
                      ))}
                    </div>
                  </div>
                </div>
              </div>
            </div>

            {/* Coluna auxiliar: prévia ao vivo + configurações + CLI */}
            <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
              <div style={groupBox}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                  <h3 style={sectionLabel}>Prévia ao vivo</h3>
                  <label style={{ ...muted, display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12 }}>
                    Prévia com o card
                    <select
                      style={{ ...input, minHeight: 32, padding: '0 8px', fontSize: 12.5, maxWidth: 210 }}
                      value={previewCard}
                      onChange={(e) => setCardKey(e.target.value)}
                    >
                      {cards.length === 0 && <option value="">nenhum card</option>}
                      {cards.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
                    </select>
                  </label>
                </div>
                <div
                  className="scroll-list"
                  style={{
                    maxHeight: 220,
                    overflowY: 'auto',
                    padding: 12,
                    border: '1px solid var(--border)',
                    borderRadius: 8,
                    background: 'var(--bg)',
                  }}
                >
                  <Preview body={d.body} cardKey={previewCard} />
                </div>
              </div>

              <div style={groupBox}>
                <h3 style={sectionLabel}>Disponibilidade</h3>
                <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                  <legend style={{ ...muted, fontSize: 12, padding: 0, marginBottom: 8 }}>Disponível para</legend>
                  {AGENT_IDS.map((a) => {
                    const checked = d.agents.includes(a)
                    const info = agentInfo(a)
                    return (
                      <label
                        key={a}
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 8,
                          minHeight: 34,
                          padding: '0 10px',
                          borderRadius: 8,
                          border: `1px solid ${checked ? '#4A5468' : '#262B36'}`,
                          background: checked ? '#1D222D' : 'var(--bg)',
                          color: checked ? '#fff' : 'var(--text-2)',
                          fontSize: 13,
                          cursor: 'pointer',
                        }}
                      >
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={(e) => set({ agents: e.target.checked ? [...d.agents, a] : d.agents.filter((x) => x !== a) })}
                        />
                        <span aria-hidden="true" style={{ width: 9, height: 9, borderRadius: 3, background: info.color }} />
                        {info.name}
                      </label>
                    )
                  })}
                </fieldset>

                <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 4, borderTop: '1px solid var(--border)' }}>
                  <label style={{ display: 'flex', alignItems: 'center', gap: 8, minHeight: 32, fontSize: 13, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={d.is_default_handoff}
                      onChange={(e) => set({ is_default_handoff: e.target.checked })}
                    />
                    Usar como prompt inicial padrão ao continuar um card com outro agente
                  </label>

                  <label style={{ display: 'flex', alignItems: 'center', gap: 8, minHeight: 32, flexWrap: 'wrap', fontSize: 13, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={d.project_id !== null}
                      disabled={projects.length === 0}
                      onChange={(e) => set({ project_id: e.target.checked ? (chosenProject?.id ?? projects[0]?.id ?? null) : null })}
                    />
                    Só neste projeto{project ? `: ${project.name}` : ''}
                    {d.project_id !== null && projects.length > 1 && (
                      <select
                        aria-label="Projeto do prompt"
                        style={{ ...input, minHeight: 32, padding: '0 8px', fontSize: 12.5 }}
                        value={d.project_id}
                        onChange={(e) => set({ project_id: Number(e.target.value) })}
                      >
                        {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
                      </select>
                    )}
                  </label>
                </div>
              </div>

              <div style={groupBox}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                  <span style={sectionLabel}>Pelo terminal</span>
                  <button
                    type="button"
                    style={{ ...btn, minHeight: 28, padding: '0 10px', fontSize: 12 }}
                    onClick={copyCli}
                  >
                    {copiedCmd ? 'Copiado!' : 'Copiar comando'}
                  </button>
                </div>
                <code
                  className="mono"
                  style={{
                    padding: '9px 11px',
                    borderRadius: 8,
                    background: 'var(--bg)',
                    border: '1px solid var(--border)',
                    overflowX: 'auto',
                    fontSize: 12,
                  }}
                >
                  {cliCommand}
                </code>
              </div>
            </div>
          </div>
        </div>

        <footer
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 8,
            padding: '12px 24px',
            borderTop: '1px solid var(--border)',
            background: '#111318',
            flexShrink: 0,
          }}
        >
          <ErrorLine error={save.error ?? remove.error} />
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
              {!isNew && !confirmDel && (
                <button type="button" style={{ ...btn, minHeight: 36, color: 'var(--err)', borderColor: '#4A2B2E' }} onClick={() => setConfirmDel(true)}>
                  Excluir
                </button>
              )}
              {!isNew && confirmDel && (
                <>
                  <button type="button" style={{ ...btn, minHeight: 36 }} onClick={() => setConfirmDel(false)}>
                    Cancelar exclusão
                  </button>
                  <button
                    type="button"
                    style={{ ...btn, minHeight: 36, borderColor: 'var(--err)', color: 'var(--err)' }}
                    disabled={remove.isPending}
                    onClick={() => remove.mutate()}
                  >
                    Confirmar exclusão
                  </button>
                </>
              )}
              {!isNew && (
                <button
                  type="button"
                  style={{ ...btn, minHeight: 36 }}
                  onClick={() => onDuplicate({ ...d, name: `${d.name} (cópia)`, slug: `${d.slug}-copia`, is_default_handoff: false })}
                >
                  Duplicar
                </button>
              )}
              {previewCard && (
                <Link to={`/cards/${previewCard}`} style={{ ...btn, minHeight: 36 }}>
                  Usar em um card…
                </Link>
              )}
            </div>

            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
              <button type="button" style={{ ...btn, minHeight: 36 }} onClick={onClose}>
                Descartar
              </button>
              <button
                type="button"
                style={{ ...btnPrimary, minHeight: 36, background: '#E8EAEE', color: '#0E1014', fontWeight: 600 }}
                disabled={save.isPending}
                onClick={() => save.mutate()}
              >
                {save.isPending ? 'Salvando…' : 'Salvar'}
              </button>
            </div>
          </div>
        </footer>
      </aside>
    </div>
  )
}
