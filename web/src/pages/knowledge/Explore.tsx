import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { del, patch, post } from '../../api/client'
import {
  DOC_KIND_META, docKindMeta, docLabel, useKnowledgeDocument, useKnowledgeDocuments,
  type AgentVisibility, type KnowledgeDocument,
} from '../../api/knowledge'
import { useMemories, useMemoryPreview, useSettings } from '../../api/queries'
import { useProjectFilter, useWithProject } from '../../app/project'
import { Markdown } from '../../ui/Markdown'
import { ErrorLine, btn, btnPrimary, input, muted } from '../card/shared'
import { openCapture, openPackDrawer } from './captureStore'
import { addToPack } from './packStore'

const VIS_TEXT: Record<string, string> = {
  auto: '⚡ Sempre',
  rag: '🔍 Sob demanda',
  human: '🔒 Só humano',
}

function DocDetailPane({ id, onDeleted }: { id: number; onDeleted: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const withProject = useWithProject()
  const detail = useKnowledgeDocument(id)
  const d = detail.data?.document
  const blocks = detail.data?.blocks ?? []

  const [editing, setEditing] = useState(false)
  const [editTitle, setEditTitle] = useState('')
  const [editBody, setEditBody] = useState('')
  const [subTab, setSubTab] = useState<'summary' | 'blocks'>('summary')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    setEditing(false)
    setSubTab('summary')
    setNotice('')
  }, [id])

  const refresh = () => qc.invalidateQueries({ queryKey: ['knowledge'] })

  const update = useMutation({
    mutationFn: (body: Record<string, unknown>) => patch<KnowledgeDocument>(`/api/knowledge/documents/${id}`, body),
    onSuccess: async () => {
      setEditing(false)
      setNotice('Alterações salvas.')
      await refresh()
    },
  })

  const remove = useMutation({
    mutationFn: () => del(`/api/knowledge/documents/${id}`),
    onSuccess: async () => {
      await refresh()
      onDeleted()
    },
  })

  const promoteRule = useMutation({
    mutationFn: (decision: string) => post('/api/memories', {
      project_id: d?.project_id ?? null,
      category: 'diretiva',
      rule: decision.slice(0, 140),
      do: decision.slice(0, 140),
      status: 'ativa',
      source: 'usuario',
      source_ref: d?.title ?? '',
    }),
    onSuccess: () => {
      setNotice('Decisão promovida para Regra de Agente!')
      qc.invalidateQueries({ queryKey: ['memories'] })
      qc.invalidateQueries({ queryKey: ['knowledge'] })
    },
  })

  if (detail.isPending) return <p className="placeholder">Carregando documento…</p>
  if (detail.error) return <ErrorLine error={detail.error} />
  if (!d) return <p style={muted}>Documento não encontrado.</p>

  const m = docKindMeta(d.doc_kind)
  const editable = d.origin === 'native' || d.origin === 'repo_folder' || d.origin === 'file'
  const vis = (d.agent_visibility || 'rag') as AgentVisibility

  const startEdit = () => {
    setEditTitle(d.title)
    setEditBody(d.body || blocks.map((b) => `## ${b.section_path}\n${b.text}`).join('\n\n'))
    setEditing(true)
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingBottom: 14, borderBottom: '1px solid var(--border)' }}>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center', fontSize: 12, color: 'var(--text-2)' }}>
          <span className="sb-badge" style={{ color: m.color, borderColor: `${m.color}66` }}>{m.icon} {m.label}</span>
          <span>{d.origin_ref || d.origins?.[0] || d.origin}</span>
          {d.tokens ? <span>· ~{d.tokens} tokens</span> : null}
          <span>· {blocks.length} blocos</span>
        </div>

        <h2 style={{ fontSize: 20, fontWeight: 700, letterSpacing: '-0.02em' }}>{docLabel(d)}</h2>

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Agentes:</span>
            <div className="sb-seg" role="group" aria-label="Visibilidade para agentes">
              {([['auto', '⚡ Sempre'], ['rag', '🔍 Sob demanda'], ['human', '🔒 Só humano']] as [AgentVisibility, string][]).map(([v, lbl]) => (
                <button key={v} type="button" className={`sb-seg-btn ${vis === v ? `active is-${v}` : ''}`}
                  disabled={update.isPending} onClick={() => update.mutate({ agent_visibility: v })}>
                  {lbl}
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            {editable && !editing && <button type="button" style={btn} onClick={startEdit}>✎ Editar</button>}
            {vis !== 'human' && blocks.length > 0 && (
              <button type="button" style={btn} onClick={() => { addToPack(blocks.map((b) => b.id)); openPackDrawer() }}>
                📦 Pinar ({blocks.length})
              </button>
            )}
            <button type="button" style={btnPrimary} onClick={() => navigate(withProject(`/conhecimento/conversar?q=${encodeURIComponent(`Sobre "${d.title}": `)}`))}>
              ✦ Perguntar
            </button>
            {editable && (
              <button type="button" style={btn} disabled={remove.isPending} onClick={() => remove.mutate()}>Apagar</button>
            )}
          </div>
        </div>
        {notice && <span role="status" style={{ fontSize: 12, color: 'var(--ok)' }}>{notice}</span>}
        <ErrorLine error={update.error ?? remove.error ?? promoteRule.error} />
      </div>

      {editing ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <input style={input} value={editTitle} onChange={(e) => setEditTitle(e.target.value)} aria-label="Título" />
          <textarea
            rows={14}
            style={{ ...input, padding: 12, fontFamily: 'var(--mono)', fontSize: 12.5, resize: 'vertical' }}
            value={editBody}
            onChange={(e) => setEditBody(e.target.value)}
            aria-label="Conteúdo Markdown"
          />
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={update.isPending || !editTitle.trim()}
              onClick={() => update.mutate({ title: editTitle, body: editBody })}>
              {update.isPending ? 'Salvando…' : 'Salvar alterações'}
            </button>
            <button type="button" style={btn} onClick={() => setEditing(false)}>Cancelar</button>
          </div>
        </div>
      ) : (
        <>
          {d.doc_kind === 'reuniao' && (
            <div style={{ display: 'flex', gap: 6 }}>
              <button type="button" className={`sb-pill ${subTab === 'summary' ? 'active' : ''}`} onClick={() => setSubTab('summary')}>✦ Resumo & Decisões</button>
              <button type="button" className={`sb-pill ${subTab === 'blocks' ? 'active' : ''}`} onClick={() => setSubTab('blocks')}>🎙 Transcrição & Blocos ({blocks.length})</button>
            </div>
          )}

          {d.summary && subTab === 'summary' && (
            <div className="sb-summary-box">
              <div style={{ fontSize: 11, fontWeight: 700, textTransform: 'uppercase', letterSpacing: '0.06em', color: '#c4b5fd' }}>
                ✦ Resumo{d.participants?.length ? ` · Participantes: ${d.participants.join(', ')}` : ''}
              </div>
              <p style={{ margin: 0, lineHeight: 1.6 }}>{d.summary}</p>
              {d.decisions && d.decisions.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 4 }}>
                  <span style={{ fontSize: 11.5, fontWeight: 600, color: 'var(--text-2)' }}>Decisões extraídas</span>
                  {d.decisions.map((dec, i) => (
                    <div key={i} className="sb-decision-row">
                      <span>• {dec}</span>
                      <button type="button" style={{ ...btn, minHeight: 28, fontSize: 11.5 }} disabled={promoteRule.isPending} onClick={() => promoteRule.mutate(dec)}>
                        ⚡ Virar Regra
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {d.body && d.doc_kind !== 'reuniao' && subTab === 'summary' ? (
            <div style={{ maxWidth: 820 }}><Markdown text={d.body} /></div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, maxWidth: 860 }}>
              {blocks.length === 0 ? (
                <p style={muted}>Nenhum bloco indexado.</p>
              ) : blocks.map((b) => (
                <div key={b.id} className="sb-chunk">
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, fontSize: 12, color: 'var(--text-2)' }}>
                    <span className="mono" style={{ color: '#93c5fd', fontSize: 11.5 }}>{b.section_path}</span>
                    {vis !== 'human' && (
                      <button type="button" style={{ ...btn, minHeight: 26, fontSize: 11.5 }} onClick={() => { addToPack([b.id]); openPackDrawer() }}>
                        + Pinar bloco
                      </button>
                    )}
                  </div>
                  <p style={{ margin: 0, whiteSpace: 'pre-wrap', lineHeight: 1.6 }}>{b.text}</p>
                </div>
              ))}
            </div>
          )}

          {((d.tags?.length ?? 0) > 0 || (d.cards?.length ?? 0) > 0) && (
            <div style={{ display: 'flex', gap: 14, flexWrap: 'wrap', paddingTop: 12, borderTop: '1px solid var(--border)', fontSize: 12 }}>
              {d.tags && d.tags.length > 0 && (
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                  <span style={muted}>Tags:</span>
                  {d.tags.map((t) => <span key={t} className="sb-badge">#{t}</span>)}
                </div>
              )}
              {d.cards && d.cards.length > 0 && (
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                  <span style={muted}>Cards:</span>
                  {d.cards.map((ck) => (
                    <button key={ck} type="button" className="sb-badge rag mono" style={{ cursor: 'pointer' }}
                      onClick={() => navigate(`/cards/${encodeURIComponent(ck)}`)}>
                      {ck} ↗
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}
        </>
      )}
    </div>
  )
}

// Tela Explorar (/conhecimento/explorar): Biblioteca unificada + Leitor/Editor
// em Split View, incluindo Regras de Agente (antigas Memórias) com Token Budget.
export function Explore() {
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const withProject = useWithProject()
  const { projectId, root, app, ids } = useProjectFilter()

  const kindParam = params.get('kind') ?? 'all'
  const docParam = params.get('doc')
  const selectedDocId = docParam && /^\d+$/.test(docParam) ? Number(docParam) : null

  const [q, setQ] = useState('')
  const [visFilter, setVisFilter] = useState<'all' | AgentVisibility>('all')
  const [showInjected, setShowInjected] = useState(false)

  const docsQ = useKnowledgeDocuments({ status: 'verificado', q: q.trim(), project: projectId })
  const family = root !== null && app === null
  const memQ = useMemories(projectId, family)
  const previewQ = useMemoryPreview(projectId)
  const budget = useSettings().data?.memory_budget_tokens ?? 2000

  const docs = useMemo(() => {
    return (docsQ.data ?? []).filter((d) => {
      const inCompany = projectId !== null || ids === null || d.global || d.project_ids.length === 0 || d.project_ids.some((pid) => ids.includes(pid))
      if (!inCompany) return false
      if (kindParam !== 'all' && kindParam !== 'regra' && (d.doc_kind || 'externo') !== kindParam) return false
      if (kindParam === 'regra' && d.doc_kind !== 'regra') return false
      if (visFilter !== 'all' && (d.agent_visibility || 'rag') !== visFilter) return false
      return true
    })
  }, [docsQ.data, projectId, ids, kindParam, visFilter])

  const activeMems = useMemo(() => {
    const term = q.trim().toLowerCase()
    return (memQ.data ?? []).filter((m) => {
      if (m.status !== 'ativa') return false
      if (visFilter === 'rag' || visFilter === 'human') return false
      if (kindParam !== 'all' && kindParam !== 'regra') return false
      if (term && !`${m.rule} ${m.do} ${m.category}`.toLowerCase().includes(term)) return false
      return true
    })
  }, [memQ.data, visFilter, kindParam, q])

  const setKind = (k: string) => setParams((prev) => {
    const next = new URLSearchParams(prev)
    if (k === 'all') next.delete('kind')
    else next.set('kind', k)
    return next
  })

  const openDoc = (id: number | null) => setParams((prev) => {
    const next = new URLSearchParams(prev)
    if (id == null) next.delete('doc')
    else next.set('doc', String(id))
    return next
  })

  useEffect(() => {
    if (selectedDocId === null && docs.length > 0 && kindParam !== 'regra') {
      openDoc(docs[0].id)
    }
  }, [selectedDocId, docs, kindParam])

  const usedTokens = previewQ.data?.tokens ?? 0
  const pct = Math.min(100, Math.round((usedTokens / Math.max(1, budget)) * 100))

  return (
    <div className="sb-explore">
      <div className="sb-explore-bar">
        <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
          <div style={{ flex: 1, minWidth: 260, position: 'relative', display: 'flex', alignItems: 'center' }}>
            <input
              type="search"
              aria-label="Buscar no Second Brain"
              style={{ ...input, width: '100%', paddingRight: 132 }}
              placeholder="Buscar por título, ADR, reunião, regra…"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
            <button
              type="button"
              className="sb-inline-ask"
              onClick={() => navigate(withProject(`/conhecimento/conversar${q.trim() ? `?q=${encodeURIComponent(q.trim())}` : ''}`))}
            >Perguntar à IA →</button>
          </div>
          <div className="sb-seg" role="group" aria-label="Filtrar por visibilidade para agentes">
            {([['all', 'Todos'], ['auto', '⚡ Sempre'], ['rag', '🔍 Sob demanda'], ['human', '🔒 Só humano']] as ['all' | AgentVisibility, string][]).map(([v, lbl]) => (
              <button key={v} type="button" className={`sb-seg-btn ${visFilter === v ? 'active' : ''}`} onClick={() => setVisFilter(v)}>{lbl}</button>
            ))}
          </div>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            <button type="button" className={`sb-pill ${kindParam === 'all' ? 'active' : ''}`} onClick={() => setKind('all')}>Todos</button>
            {Object.entries(DOC_KIND_META).map(([k, meta]) => (
              <button key={k} type="button" className={`sb-pill ${kindParam === k ? 'active' : ''}`} onClick={() => setKind(k)}>
                {meta.icon} {meta.label}
              </button>
            ))}
          </div>
          <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{docs.length + activeMems.length} itens</span>
        </div>

        {(kindParam === 'regra' || visFilter === 'auto') && (
          <div className="sb-budget-strip">
            <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
              <strong style={{ color: '#d4c4ff' }}>⚡ Regras de Agente (injeção automática)</strong>
              <span className="mono" style={{ fontSize: 12 }}>{activeMems.length} regras · {usedTokens} / {budget} tokens ({pct}%)</span>
              <div className="sb-budget-bar"><div className="sb-budget-fill" style={{ width: `${pct}%` }} /></div>
            </div>
            <div style={{ display: 'flex', gap: 8 }}>
              <button type="button" style={{ ...btn, minHeight: 28, fontSize: 12 }} onClick={() => setShowInjected((v) => !v)}>
                {showInjected ? 'Ocultar bloco' : 'Ver bloco injetado'}
              </button>
              <button type="button" style={{ ...btn, minHeight: 28, fontSize: 12 }} onClick={() => navigate(withProject('/conhecimento/memorias'))}>
                Gerenciar todas
              </button>
            </div>
          </div>
        )}

        {showInjected && previewQ.data?.block && (
          <pre className="mono" style={{ margin: 0, padding: 12, borderRadius: 8, background: 'var(--surface)', border: '1px solid var(--border)', whiteSpace: 'pre-wrap', fontSize: 12, maxHeight: 220, overflow: 'auto' }}>
            {previewQ.data.block}
          </pre>
        )}
      </div>

      <div className="sb-split">
        <div className="sb-list-pane" aria-label="Itens do Second Brain">
          <ErrorLine error={docsQ.error} />
          {docsQ.isPending && <p className="placeholder">Carregando…</p>}
          {!docsQ.isPending && docs.length === 0 && activeMems.length === 0 && (
            <div style={{ padding: 24, textAlign: 'center', display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'center' }}>
              <span style={muted}>Nenhum item encontrado neste filtro.</span>
              <button type="button" style={btnPrimary} onClick={() => openCapture({ tab: 'create', projectId })}>+ Criar nota / ADR</button>
            </div>
          )}

          {docs.map((d) => {
            const m = docKindMeta(d.doc_kind)
            const vis = d.agent_visibility || 'rag'
            return (
              <button key={`d-${d.id}`} type="button" className={`sb-doc-card ${selectedDocId === d.id ? 'selected' : ''}`} onClick={() => openDoc(d.id)}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 11.5, color: 'var(--text-2)' }}>
                  <span className="sb-dot" style={{ background: m.color }} />
                  <span>{m.label}</span>
                  <span>·</span>
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{d.origin_ref || d.origins?.[0] || d.origin}</span>
                </div>
                <div style={{ fontWeight: 600, fontSize: 13.5, color: 'var(--text)', textAlign: 'left', lineHeight: 1.35 }}>{docLabel(d)}</div>
                {d.summary && <div className="sb-doc-excerpt">{d.summary}</div>}
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', width: '100%' }}>
                  <span style={{ fontSize: 11, color: '#6c7483' }}>{d.blocks} blocos</span>
                  <span className={`sb-badge ${vis}`}>{VIS_TEXT[vis] ?? vis}</span>
                </div>
              </button>
            )
          })}

          {activeMems.map((m) => (
            <button key={`m-${m.id}`} type="button" className="sb-doc-card" onClick={() => navigate(withProject('/conhecimento/memorias'))}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 11.5, color: '#f59e0b' }}>
                <span className="sb-dot" style={{ background: '#f59e0b' }} />
                <span>Regra de Agente · {m.category}</span>
              </div>
              <div style={{ fontWeight: 600, fontSize: 13.5, color: 'var(--text)', textAlign: 'left' }}>{m.rule}</div>
              {m.do && <div className="sb-doc-excerpt">Faça assim: {m.do}</div>}
              <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%' }}>
                <span style={{ fontSize: 11, color: '#6c7483' }}>{m.source}</span>
                <span className="sb-badge auto">⚡ Sempre</span>
              </div>
            </button>
          ))}
        </div>

        <div className="sb-detail-pane">
          {selectedDocId !== null ? (
            <DocDetailPane id={selectedDocId} onDeleted={() => openDoc(null)} />
          ) : (
            <div style={{ padding: 32, textAlign: 'center', display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'center' }}>
              <strong style={{ fontSize: 15 }}>Selecione um item à esquerda</strong>
              <span style={muted}>Ou crie uma nova nota, ADR ou Regra de Agente diretamente no Cockpit.</span>
              <button type="button" style={btnPrimary} onClick={() => openCapture({ tab: 'create', projectId })}>+ Novo item</button>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
