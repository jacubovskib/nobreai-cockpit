import { useEffect, useRef, useState, type CSSProperties, type DragEvent, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post } from '../../api/client'
import { useProjects } from '../../api/queries'
import type { DocKind, KnowledgeDocument } from '../../api/knowledge'
import { displayName, useProjectFilter, useWithProject } from '../../app/project'
import { ErrorLine, btn, btnPrimary, input, muted } from '../card/shared'
import { closeCapture, openCapture, setCaptureTab, useCaptureState, type CaptureTab } from './captureStore'

const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 5, fontSize: 12.5, color: 'var(--text-2)' }

const TEMPLATES: Record<string, string> = {
  adr: '## Contexto\nQual problema técnico ou de negócio motivou esta decisão?\n\n## Decisão\nO que decidimos fazer.\n\n## Consequências\nTrade-offs e impactos para o time e agentes.',
  reuniao: '## Participantes\n-\n\n## Resumo\n-\n\n## Decisões e próximos passos\n- ',
  spec: '## Objetivo\n-\n\n## Escopo\n-\n\n## Critérios de aceite\n- ',
  nota: '',
}

async function uploadFile(file: File, projectId: number | null): Promise<KnowledgeDocument> {
  const fd = new FormData()
  fd.append('file', file)
  if (projectId != null) fd.append('project_id', String(projectId))
  const res = await fetch('/api/knowledge/import', { method: 'POST', body: fd })
  if (!res.ok) {
    let msg = `erro ${res.status}`
    try {
      const j = (await res.json()) as { error?: string }
      if (j.error) msg = j.error
    } catch { /* ignore */ }
    throw new Error(msg)
  }
  return res.json() as Promise<KnowledgeDocument>
}

// Gaveta global de captura do Second Brain (Ctrl/Cmd + Shift + K ou botão
// "Capturar" no topo de todas as telas).
export function CaptureDrawer() {
  const st = useCaptureState()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const withProject = useWithProject()
  const { projectId: globalProj } = useProjectFilter()
  const projects = (useProjects().data ?? []).filter((p) => p.kind !== 'group')

  const [drag, setDrag] = useState(false)
  const [projectChoice, setProjectChoice] = useState<string>('')
  const [pasteText, setPasteText] = useState('')
  const [kind, setKind] = useState<DocKind>('adr')
  const [title, setTitle] = useState('')
  const [body, setBody] = useState(TEMPLATES.adr)
  const [vis, setVis] = useState<'rag' | 'auto' | 'human'>('rag')
  const [pathGlob, setPathGlob] = useState('')
  const [saveToRepo, setSaveToRepo] = useState(false)
  const [ruleText, setRuleText] = useState('')
  const [doText, setDoText] = useState('')
  const [ruleCat, setRuleCat] = useState('diretiva')
  const fileRef = useRef<HTMLInputElement>(null)

  // Atalho global Ctrl/Cmd + Shift + K
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        openCapture({ tab: 'drop', projectId: globalProj })
      } else if (e.key === 'Escape' && st.open) {
        closeCapture()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [globalProj, st.open])

  // Sincroniza projeto sugerido ao abrir
  useEffect(() => {
    if (!st.open) return
    const pid = st.projectId ?? globalProj
    setProjectChoice(pid != null ? String(pid) : '')
  }, [st.open, st.projectId, globalProj])

  const selectedProjectId = projectChoice ? Number(projectChoice) : null
  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['knowledge'] }),
    qc.invalidateQueries({ queryKey: ['memories'] }),
  ])

  const importFile = useMutation({
    mutationFn: (file: File) => uploadFile(file, selectedProjectId),
    onSuccess: async () => {
      await refresh()
      closeCapture()
      navigate(withProject('/conhecimento/inbox'))
    },
  })

  const importPaste = useMutation({
    mutationFn: () => {
      const raw = pasteText.trim()
      const isUrl = /^https?:\/\/\S+$/i.test(raw)
      return post<KnowledgeDocument>('/api/knowledge/import', {
        url: isUrl ? raw : '',
        text: isUrl ? '' : raw,
        filename: isUrl ? 'link-web.txt' : 'anotacao-colada.md',
        project_id: selectedProjectId,
      })
    },
    onSuccess: async () => {
      setPasteText('')
      await refresh()
      closeCapture()
      navigate(withProject('/conhecimento/inbox'))
    },
  })

  const createDoc = useMutation({
    mutationFn: async () => {
      if (kind === 'regra') {
        await post('/api/memories', {
          project_id: selectedProjectId,
          category: ruleCat,
          rule: ruleText.trim(),
          do: doText.trim(),
          status: 'ativa',
          source: 'usuario',
        })
        return null
      }
      return post<KnowledgeDocument>('/api/knowledge/documents', {
        title: title.trim(),
        doc_kind: kind,
        agent_visibility: vis,
        path_glob: pathGlob.trim(),
        project_id: selectedProjectId,
        body,
        tags: [kind],
        link_to_doc_ids: st.linkToDocId ? [st.linkToDocId] : [],
        save_to_repo: saveToRepo && selectedProjectId != null,
      })
    },
    onSuccess: async (doc) => {
      const linked = st.linkToDocId != null
      setTitle('')
      setBody(TEMPLATES.adr)
      setRuleText('')
      setDoText('')
      setPathGlob('')
      await refresh()
      closeCapture()
      if (linked) navigate(withProject('/conhecimento'))
      else if (doc) navigate(withProject(`/conhecimento/explorar?doc=${doc.id}`))
      else navigate(withProject('/conhecimento/explorar?kind=regra'))
    },
  })

  if (!st.open) return null

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDrag(false)
    const file = e.dataTransfer.files?.[0]
    if (file) importFile.mutate(file)
  }

  const changeKind = (next: DocKind) => {
    setKind(next)
    if (next === 'regra') {
      setVis('auto')
      setSaveToRepo(false)
    } else {
      setVis('rag')
      setBody(TEMPLATES[next] ?? '')
    }
  }

  const submitCreate = (e: FormEvent) => {
    e.preventDefault()
    if (kind === 'regra' ? ruleText.trim() === '' || doText.trim() === '' : title.trim() === '') return
    createDoc.mutate()
  }

  const tabs: [CaptureTab, string][] = [
    ['drop', '⬆ Soltar arquivo'],
    ['paste', '🔗 Colar link / texto'],
    ['create', '✦ Criar nota / ADR'],
  ]

  return (
    <div className="sb-backdrop" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) closeCapture() }}>
      <aside className="sb-drawer" role="dialog" aria-label="Capturar no Second Brain">
        <div className="sb-drawer-head">
          <div>
            <strong style={{ fontSize: 15 }}>Capturar conhecimento</strong>
            <div style={{ ...muted, fontSize: 12 }}>
              {st.linkToDocTitle
                ? `Será conectado diretamente a "${st.linkToDocTitle}"`
                : 'Atalho global: Ctrl/Cmd + Shift + K'}
            </div>
          </div>
          <button type="button" style={{ ...btn, minHeight: 30, padding: '0 10px' }} aria-label="Fechar captura" onClick={closeCapture}>✕</button>
        </div>

        <div className="sb-drawer-tabs" role="tablist">
          {tabs.map(([id, lbl]) => (
            <button key={id} type="button" role="tab" aria-selected={st.tab === id}
              className={`sb-tab ${st.tab === id ? 'active' : ''}`} onClick={() => setCaptureTab(id)}>
              {lbl}
            </button>
          ))}
        </div>

        <div className="sb-drawer-body">
          <label style={field}>Projeto de destino
            <select style={input} value={projectChoice} onChange={(e) => setProjectChoice(e.target.value)}>
              <option value="">Global (todos os projetos)</option>
              {projects.map((p) => <option key={p.id} value={String(p.id)}>{displayName(p, projects)}</option>)}
            </select>
          </label>

          {st.tab === 'drop' && (
            <>
              <div
                className={`sb-dropzone ${drag ? 'drag' : ''}`}
                onDragOver={(e) => { e.preventDefault(); setDrag(true) }}
                onDragLeave={() => setDrag(false)}
                onDrop={onDrop}
              >
                <strong style={{ fontSize: 14 }}>Arraste e solte um arquivo aqui</strong>
                <span style={{ ...muted, fontSize: 12.5 }}>
                  Suporta <code className="mono">.md .txt .vtt .srt .docx .pdf</code> (até 10 MB). O original fica guardado localmente e o item cai pré-classificado no <strong>Inbox</strong>.
                </span>
                <input
                  ref={fileRef}
                  type="file"
                  accept=".md,.markdown,.txt,.vtt,.srt,.docx,.pdf"
                  style={{ display: 'none' }}
                  onChange={(e) => {
                    const f = e.target.files?.[0]
                    if (f) importFile.mutate(f)
                    e.target.value = ''
                  }}
                />
                <button type="button" style={btnPrimary} disabled={importFile.isPending} onClick={() => fileRef.current?.click()}>
                  {importFile.isPending ? 'Importando e extraindo blocos…' : 'Escolher arquivo'}
                </button>
              </div>
              <ErrorLine error={importFile.error} />
            </>
          )}

          {st.tab === 'paste' && (
            <form onSubmit={(e) => { e.preventDefault(); if (pasteText.trim()) importPaste.mutate() }} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <label style={field}>URL ou texto bruto (anotação de call, Slack, trecho de doc)
                <textarea
                  rows={8}
                  style={{ ...input, padding: 10, resize: 'vertical' }}
                  value={pasteText}
                  onChange={(e) => setPasteText(e.target.value)}
                  placeholder="Cole uma URL (https://…) ou um texto para pré-classificar no Inbox…"
                />
              </label>
              <ErrorLine error={importPaste.error} />
              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                <button type="button" style={btn} onClick={closeCapture}>Cancelar</button>
                <button type="submit" style={btnPrimary} disabled={!pasteText.trim() || importPaste.isPending}>
                  {importPaste.isPending ? 'Enviando…' : 'Enviar ao Inbox'}
                </button>
              </div>
            </form>
          )}

          {st.tab === 'create' && (
            <form onSubmit={submitCreate} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                <label style={field}>Tipo
                  <select style={input} value={kind} onChange={(e) => changeKind(e.target.value as DocKind)}>
                    <option value="adr">◆ ADR / Decisão</option>
                    <option value="nota">✎ Nota livre</option>
                    <option value="reuniao">🎙 Ata de reunião</option>
                    <option value="spec">◈ Spec / Plano</option>
                    <option value="regra">⚡ Regra de Agente</option>
                  </select>
                </label>
                {kind !== 'regra' ? (
                  <label style={field}>Uso por agentes
                    <select style={input} value={vis} onChange={(e) => setVis(e.target.value as 'rag' | 'auto' | 'human')}>
                      <option value="rag">🔍 Sob demanda (RAG)</option>
                      <option value="auto">⚡ Sempre no contexto</option>
                      <option value="human">🔒 Só humano</option>
                    </select>
                  </label>
                ) : (
                  <label style={field}>Categoria
                    <select style={input} value={ruleCat} onChange={(e) => setRuleCat(e.target.value)}>
                      <option value="diretiva">Diretiva</option>
                      <option value="dominio">Domínio</option>
                      <option value="execucao">Execução</option>
                      <option value="shell">Shell</option>
                    </select>
                  </label>
                )}
              </div>

              {kind === 'regra' ? (
                <>
                  <label style={field}>Regra (o que sempre lembrar)
                    <textarea rows={2} style={{ ...input, padding: 10 }} value={ruleText} onChange={(e) => setRuleText(e.target.value)}
                      placeholder="Ex.: Nunca alterar migração SQLite já publicada no main" />
                  </label>
                  <label style={field}>Faça assim (ação concreta)
                    <textarea rows={2} style={{ ...input, padding: 10 }} value={doText} onChange={(e) => setDoText(e.target.value)}
                      placeholder="Ex.: Crie sempre a próxima migração sequencial em internal/store/migrations/" />
                  </label>
                </>
              ) : (
                <>
                  <label style={field}>Título
                    <input style={input} value={title} onChange={(e) => setTitle(e.target.value)}
                      placeholder={kind === 'adr' ? 'Ex.: ADR-014 — Cache local de blocos' : 'Título do documento'} />
                  </label>

                  {(kind === 'adr' || kind === 'nota') && selectedProjectId != null && (
                    <div style={{ padding: 10, borderRadius: 8, background: 'var(--bg)', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 6, fontSize: 12.5 }}>
                      <span style={{ ...muted, fontWeight: 600 }}>Onde este documento mora?</span>
                      <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
                        <input type="radio" name="docHome" checked={!saveToRepo} onChange={() => setSaveToRepo(false)} />
                        <span>Só no Second Brain (banco local)</span>
                      </label>
                      <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
                        <input type="radio" name="docHome" checked={saveToRepo} onChange={() => setSaveToRepo(true)} />
                        <span>Gravar <code className="mono">.md</code> no repositório Git (sem commit automático)</span>
                      </label>
                    </div>
                  )}

                  {vis === 'auto' && (
                    <label style={field}>Gatilho condicional por pasta (opcional)
                      <input style={input} value={pathGlob} onChange={(e) => setPathGlob(e.target.value)} placeholder="Ex.: internal/payments/**" />
                    </label>
                  )}

                  <label style={field}>Conteúdo (Markdown)
                    <textarea rows={8} style={{ ...input, padding: 10, fontFamily: 'var(--mono)', fontSize: 12.5, resize: 'vertical' }}
                      value={body} onChange={(e) => setBody(e.target.value)} />
                  </label>
                </>
              )}

              <ErrorLine error={createDoc.error} />
              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                <button type="button" style={btn} onClick={closeCapture}>Cancelar</button>
                <button
                  type="submit"
                  style={btnPrimary}
                  disabled={createDoc.isPending || (kind === 'regra' ? !ruleText.trim() || !doText.trim() : !title.trim())}
                >
                  {createDoc.isPending ? 'Salvando…' : 'Salvar e ativar'}
                </button>
              </div>
            </form>
          )}
        </div>
      </aside>
    </div>
  )
}
