import { useEffect, useMemo, useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, patch, post } from '../../api/client'
import {
  docLabel, useKnowledgeDocument, useKnowledgeDocuments,
  type AgentVisibility, type DocKind, type KnowledgeDocBlock, type KnowledgeDocument,
} from '../../api/knowledge'
import { useMemories, useProjects } from '../../api/queries'
import type { Memory } from '../../api/types'
import { displayName, useProjectFilter } from '../../app/project'
import { ErrorLine, btn, btnPrimary, input, muted } from '../card/shared'
import { blockDiff } from './blockDiff'
import { openCapture } from './captureStore'

const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }

type InboxEntry =
  | { kind: 'doc'; key: string; doc: KnowledgeDocument }
  | { kind: 'memory'; key: string; mem: Memory }

function DocTriageDetail({ doc, onDone }: { doc: KnowledgeDocument; onDone: (msg: string) => void }) {
  const qc = useQueryClient()
  const detail = useKnowledgeDocument(doc.id)
  const projects = (useProjects().data ?? []).filter((p) => p.kind !== 'group')
  const d = detail.data?.document ?? doc

  const [title, setTitle] = useState(d.title)
  const [docKind, setDocKind] = useState<DocKind>((d.doc_kind as DocKind) || 'nota')
  const [vis, setVis] = useState<AgentVisibility>((d.agent_visibility as AgentVisibility) || 'rag')
  const [projectChoice, setProjectChoice] = useState(d.project_id != null ? String(d.project_id) : '')
  const [summary, setSummary] = useState(d.summary ?? '')
  const [addRule, setAddRule] = useState(false)
  const [ruleText, setRuleText] = useState('')
  const [doText, setDoText] = useState('')
  const [selectedLinks, setSelectedLinks] = useState<number[]>([])
  const [supersedeOld, setSupersedeOld] = useState(true)

  useEffect(() => {
    setTitle(d.title)
    setDocKind(((d.doc_kind as DocKind) || 'nota'))
    setVis(((d.agent_visibility as AgentVisibility) || 'rag'))
    setProjectChoice(d.project_id != null ? String(d.project_id) : '')
    setSummary(d.summary ?? '')
    setAddRule(false)
    setRuleText(d.decisions?.[0] ?? '')
    setDoText(d.decisions?.[0] ?? '')
    setSelectedLinks((d.auto_links ?? []).map((a) => a.doc_id))
    setSupersedeOld(Boolean(d.conflict))
  }, [d.id, d.title, d.doc_kind, d.agent_visibility, d.project_id, d.summary])

  const invalidate = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['knowledge'] }),
    qc.invalidateQueries({ queryKey: ['memories'] }),
  ])

  const approveImport = useMutation({
    mutationFn: () => post(`/api/knowledge/documents/${d.id}/approve`, {
      title: title.trim() || d.title,
      doc_kind: docKind,
      agent_visibility: vis,
      project_id: projectChoice ? Number(projectChoice) : null,
      clear_project: projectChoice === '',
      summary,
      link_to_doc_ids: selectedLinks,
      supersede_doc_id: d.conflict && supersedeOld ? d.conflict.doc_id : null,
      create_rule: addRule && ruleText.trim() ? { rule: ruleText.trim(), do: doText.trim() || ruleText.trim(), category: 'diretiva' } : undefined,
    }),
    onSuccess: async () => {
      await invalidate()
      onDone(`"${title.trim() || d.title}" aprovado e ativo no Second Brain.`)
    },
  })

  const reviewAction = useMutation({
    mutationFn: (action: string) => post(`/api/knowledge/documents/${d.id}/review`, {
      action,
      expect_version: d.pending_version ?? d.version,
    }),
    onSuccess: async (_r, action) => {
      await invalidate()
      onDone(action === 'aceitar' ? 'Versão nova aceita.' : action === 'aprovar' ? 'Página aprovada.' : 'Item descartado do Inbox.')
    },
    onSettled: invalidate,
  })

  const isImported = d.review_reason === 'importado' || d.review_reason === 'destilado' || d.review_reason === 'conflito'
  const diff = detail.data && d.review_reason === 'mudou_muito' ? blockDiff(detail.data.blocks, detail.data.pending) : null
  const err = approveImport.error ?? (reviewAction.error instanceof ApiError && reviewAction.error.status === 409
    ? new Error('A página mudou enquanto você decidia; a tela já mostra a versão nova.')
    : reviewAction.error)
  const busy = approveImport.isPending || reviewAction.isPending

  return (
    <>
      <div className="sb-inbox-scroll">
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
          {d.review_reason === 'destilado' && <span className="sb-badge auto">✦ Destilado no nobre done</span>}
          {d.review_reason === 'conflito' && <span className="sb-badge warn">⚠ Possível contradição</span>}
          {isImported && d.review_reason !== 'destilado' && d.review_reason !== 'conflito' && <span className="sb-badge auto">✦ Pré-classificado</span>}
          {d.review_reason === 'mudou_muito' && <span className="sb-badge warn">⚠ Mudou muito ({d.change_pct}%)</span>}
          {d.review_reason === 'fora_da_base' && <span className="sb-badge rag">Fora da base</span>}
          <span className="mono" style={{ fontSize: 12, color: '#93c5fd' }}>{d.origin_ref || d.origins?.[0] || d.origin}</span>
          <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{detail.data?.blocks?.length ?? d.blocks} blocos</span>
        </div>

        <h2 style={{ fontSize: 20, fontWeight: 700, letterSpacing: '-0.02em' }}>{docLabel(d)}</h2>
        <ErrorLine error={detail.error ?? err} />

        {d.conflict && (
          <div style={{ padding: 12, borderRadius: 10, background: 'rgba(239,68,68,0.1)', border: '1px solid rgba(239,68,68,0.38)', display: 'flex', flexDirection: 'column', gap: 6 }}>
            <strong style={{ fontSize: 13, color: '#fca5a5' }}>⚠ Conflito detectado com "{d.conflict.title}"</strong>
            <span style={{ fontSize: 12.5, color: 'var(--text-2)' }}>{d.conflict.reason}</span>
            <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12.5, cursor: 'pointer', marginTop: 2 }}>
              <input type="checkbox" checked={supersedeOld} onChange={(e) => setSupersedeOld(e.target.checked)} />
              <span>Marcar "{d.conflict.title}" como substituída (cria elo <code className="mono">supersedes</code>)</span>
            </label>
          </div>
        )}

        {(d.auto_links?.length ?? 0) > 0 && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text-2)' }}>✦ Auto-conexões sugeridas no Grafo</span>
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
              {d.auto_links!.map((al) => {
                const on = selectedLinks.includes(al.doc_id)
                return (
                  <button
                    key={al.doc_id}
                    type="button"
                    onClick={() => setSelectedLinks((prev) => on ? prev.filter((x) => x !== al.doc_id) : [...prev, al.doc_id])}
                    style={{
                      height: 26,
                      padding: '0 10px',
                      borderRadius: 999,
                      border: `1px solid ${on ? 'rgba(139,92,246,0.55)' : 'var(--border-1)'}`,
                      background: on ? 'rgba(139,92,246,0.16)' : 'var(--bg-2)',
                      color: on ? '#ddd6fe' : 'var(--text-2)',
                      fontSize: 12,
                      cursor: 'pointer',
                    }}
                  >
                    {on ? '✓ ' : '+ '}{al.title}
                  </button>
                )
              })}
            </div>
          </div>
        )}

        {isImported ? (
          <>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 12 }}>
              <label style={field}>Tipo
                <select style={input} value={docKind} onChange={(e) => setDocKind(e.target.value as DocKind)}>
                  <option value="reuniao">🎙 Reunião / Ata</option>
                  <option value="adr">◆ ADR / Decisão</option>
                  <option value="spec">◈ Spec / Plano</option>
                  <option value="externo">↗ Doc de Negócio</option>
                  <option value="nota">✎ Nota</option>
                  <option value="regra">⚡ Regra</option>
                </select>
              </label>
              <label style={field}>Título
                <input style={input} value={title} onChange={(e) => setTitle(e.target.value)} />
              </label>
              <label style={field}>Projeto
                <select style={input} value={projectChoice} onChange={(e) => setProjectChoice(e.target.value)}>
                  <option value="">Global (todos os projetos)</option>
                  {projects.map((p) => <option key={p.id} value={String(p.id)}>{displayName(p, projects)}</option>)}
                </select>
              </label>
              <label style={field}>Uso por agentes
                <select style={input} value={vis} onChange={(e) => setVis(e.target.value as AgentVisibility)}>
                  <option value="rag">🔍 Sob demanda (RAG)</option>
                  <option value="auto">⚡ Sempre no contexto</option>
                  <option value="human">🔒 Só humano</option>
                </select>
              </label>
            </div>

            <label style={field}>Resumo
              <textarea rows={3} style={{ ...input, padding: 10 }} value={summary} onChange={(e) => setSummary(e.target.value)} />
            </label>

            <div style={{ padding: 12, borderRadius: 10, background: 'rgba(245,158,11,0.08)', border: '1px solid rgba(245,158,11,0.3)', display: 'flex', flexDirection: 'column', gap: 8 }}>
              <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', fontSize: 13 }}>
                <input type="checkbox" checked={addRule} onChange={(e) => setAddRule(e.target.checked)} />
                <strong style={{ color: 'var(--warn)' }}>⚡ Também criar Regra de Agente (Memória) a partir deste item</strong>
              </label>
              {addRule && (
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                  <input style={input} value={ruleText} onChange={(e) => setRuleText(e.target.value)} placeholder="Regra curta" />
                  <input style={input} value={doText} onChange={(e) => setDoText(e.target.value)} placeholder="Faça assim" />
                </div>
              )}
            </div>

            {detail.data && detail.data.blocks.length > 0 && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text-2)' }}>Prévia dos blocos extraídos ({detail.data.blocks.length})</span>
                {detail.data.blocks.slice(0, 6).map((b: KnowledgeDocBlock) => (
                  <div key={b.id} className="sb-chunk">
                    <span className="mono" style={{ fontSize: 11, color: '#93c5fd' }}>{b.section_path}</span>
                    <p style={{ margin: 0, whiteSpace: 'pre-wrap', fontSize: 13 }}>{b.text}</p>
                  </div>
                ))}
              </div>
            )}
          </>
        ) : diff ? (
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
            <div className="sb-diff-col out">
              <strong style={{ fontSize: 11.5, color: 'var(--err)' }}>− SAÍRAM</strong>
              {diff.out.map((b, i) => <p key={i} style={{ margin: '6px 0 0', fontSize: 13, whiteSpace: 'pre-wrap' }}>• {b.text}</p>)}
            </div>
            <div className="sb-diff-col in">
              <strong style={{ fontSize: 11.5, color: '#86efac' }}>+ ENTRARAM</strong>
              {diff.in.map((b, i) => <p key={i} style={{ margin: '6px 0 0', fontSize: 13, whiteSpace: 'pre-wrap' }}>• {b.text}</p>)}
            </div>
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {(detail.data?.blocks ?? []).map((b) => (
              <div key={b.id} className="sb-chunk">
                <span className="mono" style={{ fontSize: 11, color: '#93c5fd' }}>{b.section_path}</span>
                <p style={{ margin: 0, whiteSpace: 'pre-wrap', fontSize: 13 }}>{b.text}</p>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="sb-inbox-foot">
        <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Nenhum bloco vai para agentes até você aprovar.</span>
        <div style={{ display: 'flex', gap: 8 }}>
          {isImported ? (
            <>
              <button type="button" style={btn} disabled={busy} onClick={() => reviewAction.mutate('tirar')}>Descartar</button>
              <button type="button" style={btnPrimary} disabled={busy} onClick={() => approveImport.mutate()}>
                {approveImport.isPending ? 'Aprovando…' : '✓ Aprovar e Ativar'}
              </button>
            </>
          ) : d.review_reason === 'fora_da_base' ? (
            <>
              <button type="button" style={btn} disabled={busy} onClick={() => reviewAction.mutate('recusar')}>Recusar</button>
              <button type="button" style={btnPrimary} disabled={busy} onClick={() => reviewAction.mutate('aprovar')}>✓ Aprovar</button>
            </>
          ) : (
            <>
              <button type="button" style={btn} disabled={busy} onClick={() => reviewAction.mutate('tirar')}>Tirar da curadoria</button>
              <button type="button" style={btnPrimary} disabled={busy} onClick={() => reviewAction.mutate('aceitar')}>✓ Aceitar versão nova</button>
            </>
          )}
        </div>
      </div>
    </>
  )
}

function MemoryTriageDetail({ mem, onDone }: { mem: Memory; onDone: (msg: string) => void }) {
  const qc = useQueryClient()
  const [rule, setRule] = useState(mem.rule)
  const [doText, setDoText] = useState(mem.do)
  useEffect(() => {
    setRule(mem.rule)
    setDoText(mem.do)
  }, [mem.id, mem.rule, mem.do])

  const act = useMutation({
    mutationFn: (status: 'ativa' | 'descartada') => patch(`/api/memories/${mem.id}`, {
      rule: rule.trim(),
      do: doText.trim() || rule.trim(),
      category: mem.category,
      project_id: mem.project_id,
      status,
    }),
    onSuccess: async (_r, status) => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['memories'] }),
        qc.invalidateQueries({ queryKey: ['knowledge'] }),
      ])
      onDone(status === 'ativa' ? 'Regra de Agente aprovada e ativa.' : 'Regra candidata descartada.')
    },
  })

  return (
    <>
      <div className="sb-inbox-scroll">
        <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          <span className="sb-badge auto">⚡ Regra de Agente candidata</span>
          <span style={{ fontSize: 12, color: 'var(--text-2)' }}>origem: {mem.source}{mem.source_ref ? ` · ${mem.source_ref}` : ''}</span>
        </div>
        <h2 style={{ fontSize: 20, fontWeight: 700 }}>{mem.rule}</h2>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
          <label style={field}>Regra
            <textarea rows={3} style={{ ...input, padding: 10 }} value={rule} onChange={(e) => setRule(e.target.value)} />
          </label>
          <label style={field}>Faça assim
            <textarea rows={3} style={{ ...input, padding: 10 }} value={doText} onChange={(e) => setDoText(e.target.value)} />
          </label>
        </div>
        <ErrorLine error={act.error} />
      </div>
      <div className="sb-inbox-foot">
        <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Ao aprovar, a regra entra no orçamento de injeção automática.</span>
        <div style={{ display: 'flex', gap: 8 }}>
          <button type="button" style={btn} disabled={act.isPending} onClick={() => act.mutate('descartada')}>Descartar</button>
          <button type="button" style={btnPrimary} disabled={act.isPending || !rule.trim()} onClick={() => act.mutate('ativa')}>⚡ Aprovar Regra</button>
        </div>
      </div>
    </>
  )
}

// Tela Inbox (/conhecimento/inbox): Triagem em largura total (Split View)
// unificando importações, diffs do Confluence e Regras candidatas.
export function Inbox() {
  const { projectId, root, app, ids } = useProjectFilter()
  const docsQ = useKnowledgeDocuments({ status: 'para_revisar' })
  const memQ = useMemories(projectId, root !== null && app === null)
  const [filter, setFilter] = useState<'all' | 'import' | 'diff' | 'rule'>('all')
  const [selectedKey, setSelectedKey] = useState<string | null>(null)
  const [notice, setNotice] = useState('')

  const entries = useMemo<InboxEntry[]>(() => {
    const out: InboxEntry[] = []
    for (const d of docsQ.data ?? []) {
      const inScope = ids === null || d.global || d.project_ids.length === 0 || d.project_ids.some((pid) => ids.includes(pid))
      if (!inScope) continue
      const isImp = d.review_reason === 'importado' || d.review_reason === 'destilado' || d.review_reason === 'conflito'
      if (filter === 'import' && !isImp) continue
      if (filter === 'diff' && isImp) continue
      if (filter === 'rule') continue
      out.push({ kind: 'doc', key: `doc:${d.id}`, doc: d })
    }
    if (filter === 'all' || filter === 'rule') {
      for (const m of memQ.data ?? []) {
        if (m.status === 'candidata') out.push({ kind: 'memory', key: `mem:${m.id}`, mem: m })
      }
    }
    return out
  }, [docsQ.data, memQ.data, ids, filter])

  useEffect(() => {
    if (entries.length === 0) setSelectedKey(null)
    else if (!entries.some((e) => e.key === selectedKey)) setSelectedKey(entries[0].key)
  }, [entries, selectedKey])

  // Atalhos J / K para navegar pela fila
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || entries.length === 0) return
      const idx = Math.max(0, entries.findIndex((x) => x.key === selectedKey))
      if (e.key.toLowerCase() === 'j') setSelectedKey(entries[(idx + 1) % entries.length].key)
      if (e.key.toLowerCase() === 'k') setSelectedKey(entries[(idx - 1 + entries.length) % entries.length].key)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [entries, selectedKey])

  const selected = entries.find((e) => e.key === selectedKey) ?? null

  return (
    <div className="sb-inbox-shell">
      <div className="sb-inbox-top">
        <div>
          <h2 style={{ fontSize: 17, fontWeight: 700, letterSpacing: '-0.02em' }}>Inbox de Triagem</h2>
          <p style={{ ...muted, margin: '2px 0 0', fontSize: 12.5 }}>
            Arquivos importados, mudanças relevantes em fontes externas e regras candidatas.
          </p>
        </div>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
          {([['all', 'Todos'], ['import', 'Importados'], ['diff', 'Mudanças'], ['rule', 'Regras']] as const).map(([k, lbl]) => (
            <button key={k} type="button" className={`sb-pill ${filter === k ? 'active' : ''}`} onClick={() => setFilter(k)}>{lbl}</button>
          ))}
          <span style={{ fontSize: 11.5, color: 'var(--text-2)' }}>J/K navegar</span>
        </div>
      </div>

      {notice && (
        <div role="status" style={{ padding: '8px 24px', background: 'rgba(12,163,12,0.12)', borderBottom: '1px solid rgba(12,163,12,0.3)', color: '#86efac', fontSize: 12.5 }}>
          {notice}
        </div>
      )}

      <div className="sb-split">
        <div className="sb-list-pane" aria-label="Fila do Inbox">
          <ErrorLine error={docsQ.error} />
          {docsQ.isPending && <p className="placeholder">Carregando Inbox…</p>}
          {!docsQ.isPending && entries.length === 0 && (
            <div style={{ padding: 24, textAlign: 'center', display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'center' }}>
              <span style={muted}>Nada pendente nesta fila.</span>
            </div>
          )}
          {entries.map((entry) => {
            const active = entry.key === selectedKey
            if (entry.kind === 'doc') {
              const d = entry.doc
              const badge = d.review_reason === 'mudou_muito' ? '⚠ Mudou muito' : d.review_reason === 'fora_da_base' ? 'Fora da base' : '✦ Importado'
              return (
                <button key={entry.key} type="button" className={`sb-doc-card ${active ? 'selected' : ''}`} onClick={() => setSelectedKey(entry.key)}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%', fontSize: 11 }}>
                    <span className={`sb-badge ${d.review_reason === 'mudou_muito' ? 'warn' : 'auto'}`}>{badge}</span>
                  </div>
                  <div style={{ fontWeight: 600, fontSize: 13.5, textAlign: 'left' }}>{docLabel(d)}</div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-2)' }}>{d.origin_ref || d.origin}</div>
                </button>
              )
            }
            const m = entry.mem
            return (
              <button key={entry.key} type="button" className={`sb-doc-card ${active ? 'selected' : ''}`} onClick={() => setSelectedKey(entry.key)}>
                <span className="sb-badge auto">⚡ Regra candidata</span>
                <div style={{ fontWeight: 600, fontSize: 13.5, textAlign: 'left' }}>{m.rule}</div>
                <div style={{ fontSize: 11.5, color: 'var(--text-2)' }}>{m.source} · {m.category}</div>
              </button>
            )
          })}
        </div>

        <div className="sb-inbox-detail">
          {selected === null ? (
            <div style={{ margin: 'auto', padding: 36, textAlign: 'center', display: 'flex', flexDirection: 'column', gap: 10, alignItems: 'center' }}>
              <div style={{ fontSize: 28 }}>✨</div>
              <strong style={{ fontSize: 16 }}>Inbox zerado</strong>
              <span style={muted}>Tudo que entrou está revisado e ativo no Second Brain.</span>
              <button type="button" style={btnPrimary} onClick={() => openCapture({ tab: 'drop', projectId })}>⬆ Importar arquivo</button>
            </div>
          ) : selected.kind === 'doc' ? (
            <DocTriageDetail key={selected.doc.id} doc={selected.doc} onDone={setNotice} />
          ) : (
            <MemoryTriageDetail key={selected.mem.id} mem={selected.mem} onDone={setNotice} />
          )}
        </div>
      </div>
    </div>
  )
}
