import { useRef, useState, type DragEvent, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { del, post } from '../../api/client'
import { useKnowledgeRepoFolders, useKnowledgeStatus } from '../../api/knowledge'
import { useProjects } from '../../api/queries'
import { displayName, useProjectFilter, useWithProject } from '../../app/project'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'
import { Base } from './Base'
import { openCapture } from './captureStore'
import { SourceFooter } from './SourceFooter'

async function uploadDropFile(file: File, projectId: number | null) {
  const fd = new FormData()
  fd.append('file', file)
  if (projectId != null) fd.append('project_id', String(projectId))
  const res = await fetch('/api/knowledge/import', { method: 'POST', body: fd })
  if (!res.ok) throw new Error(`erro ${res.status}`)
  return res.json()
}

// Tela Fontes (/conhecimento/fontes): 4 categorias modulares e independentes —
// Pastas de Repositórios, Arquivos Importados, Nativo do Cockpit e Conectores Externos.
export function Sources() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const withProject = useWithProject()
  const { projectId } = useProjectFilter()
  const projects = (useProjects().data ?? []).filter((p) => p.kind !== 'group')
  const foldersQ = useKnowledgeRepoFolders(projectId)
  const statusQ = useKnowledgeStatus()

  const [addingFolder, setAddingFolder] = useState(false)
  const [folderProj, setFolderProj] = useState(projectId != null ? String(projectId) : '')
  const [relPath, setRelPath] = useState('docs/adr')
  const [drag, setDrag] = useState(false)
  const [showConfluence, setShowConfluence] = useState(false)
  const [notice, setNotice] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)

  const refresh = () => qc.invalidateQueries({ queryKey: ['knowledge'] })

  const addFolder = useMutation({
    mutationFn: () => post('/api/knowledge/repo-folders', {
      project_id: Number(folderProj || projects[0]?.id),
      rel_path: relPath.trim(),
    }),
    onSuccess: async () => {
      setAddingFolder(false)
      setNotice(`Pasta ${relPath.trim()} cadastrada e sincronizada.`)
      await refresh()
    },
  })

  const syncFolder = useMutation({
    mutationFn: (id: number) => post<{ synced: number }>(`/api/knowledge/repo-folders/${id}/sync`),
    onSuccess: async (r) => {
      setNotice(`Pasta sincronizada: ${r.synced} documento(s).`)
      await refresh()
    },
  })

  const removeFolder = useMutation({
    mutationFn: (id: number) => del(`/api/knowledge/repo-folders/${id}`),
    onSuccess: async () => {
      setNotice('Pasta removida da monitoração.')
      await refresh()
    },
  })

  const importFile = useMutation({
    mutationFn: (file: File) => uploadDropFile(file, projectId),
    onSuccess: async () => {
      await refresh()
      navigate(withProject('/conhecimento/inbox'))
    },
  })

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDrag(false)
    const f = e.dataTransfer.files?.[0]
    if (f) importFile.mutate(f)
  }

  const submitFolder = (e: FormEvent) => {
    e.preventDefault()
    if (!relPath.trim() || (!folderProj && projects.length === 0)) return
    addFolder.mutate()
  }

  const confState = statusQ.data?.connection.state ?? 'sem_credencial'

  return (
    <div className="sb-sources-wrap">
      {notice && <p role="status" style={{ margin: 0, color: 'var(--ok)', fontSize: 13 }}>{notice}</p>}

      {/* 1. Pastas de Repositórios */}
      <section style={panel} aria-labelledby="sb-src-repo">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, flexWrap: 'wrap' }}>
          <div>
            <h2 id="sb-src-repo" style={h2}>1. Pastas de Repositórios (Auto-sync · Custo 0 tokens)</h2>
            <p style={{ ...muted, margin: '4px 0 0' }}>
              Marque pastas como <code className="mono">docs/adr</code> ou <code className="mono">docs/superpowers/specs</code>. Os arquivos <code className="mono">.md/.txt</code> entram direto ativos no Grafo e na busca.
            </p>
          </div>
          {!addingFolder && (
            <button type="button" style={btnPrimary} disabled={projects.length === 0} onClick={() => {
              setFolderProj(projectId != null ? String(projectId) : String(projects[0]?.id ?? ''))
              setAddingFolder(true)
            }}>+ Monitorar pasta</button>
          )}
        </div>

        {addingFolder && (
          <form onSubmit={submitFolder} style={{ display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'flex-end', padding: 12, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)' }}>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }}>Projeto
              <select style={input} value={folderProj} onChange={(e) => setFolderProj(e.target.value)}>
                {projects.map((p) => <option key={p.id} value={String(p.id)}>{displayName(p, projects)}</option>)}
              </select>
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)', flex: 1, minWidth: 220 }}>Pasta relativa no repositório
              <input style={input} value={relPath} onChange={(e) => setRelPath(e.target.value)} placeholder="docs/adr" />
            </label>
            <button type="submit" style={btnPrimary} disabled={addFolder.isPending || !relPath.trim()}>
              {addFolder.isPending ? 'Sincronizando…' : 'Adicionar e sincronizar'}
            </button>
            <button type="button" style={btn} onClick={() => setAddingFolder(false)}>Cancelar</button>
          </form>
        )}

        <ErrorLine error={foldersQ.error ?? addFolder.error ?? syncFolder.error ?? removeFolder.error} />
        {foldersQ.data && foldersQ.data.length === 0 && (
          <p style={{ ...muted, margin: 0 }}>Nenhuma pasta monitorada ainda. Clique em <strong>+ Monitorar pasta</strong> para indexar ADRs e specs direto do Git.</p>
        )}
        {foldersQ.data && foldersQ.data.length > 0 && (
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))', gap: 12 }}>
            {foldersQ.data.map((f) => (
              <div key={f.id} style={{ padding: 14, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                  <strong className="mono" style={{ fontSize: 13 }}>{f.project_name}</strong>
                  <span className="sb-badge rag">{f.doc_count} docs</span>
                </div>
                <span className="mono" style={{ fontSize: 12, color: '#93c5fd' }}>📁 {f.rel_path}</span>
                {f.last_error && <span style={{ fontSize: 12, color: 'var(--warn)' }}>{f.last_error}</span>}
                <div style={{ display: 'flex', gap: 8, marginTop: 'auto' }}>
                  <button type="button" style={{ ...btn, minHeight: 30, fontSize: 12 }} disabled={syncFolder.isPending} onClick={() => syncFolder.mutate(f.id)}>
                    Sincronizar
                  </button>
                  <button type="button" style={{ ...btn, minHeight: 30, fontSize: 12 }} disabled={removeFolder.isPending} onClick={() => removeFolder.mutate(f.id)}>
                    Remover
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* 2. Importação de Arquivos */}
      <section style={panel} aria-labelledby="sb-src-files">
        <div>
          <h2 id="sb-src-files" style={h2}>2. Arquivos & Transcrições Importadas</h2>
          <p style={{ ...muted, margin: '4px 0 0' }}>
            Solte <code className="mono">.vtt</code>, <code className="mono">.srt</code>, <code className="mono">.docx</code>, <code className="mono">.pdf</code>, <code className="mono">.md</code> ou <code className="mono">.txt</code>. Também acessível de qualquer tela via <code className="mono">Ctrl/Cmd+Shift+K</code>.
          </p>
        </div>
        <div
          className={`sb-dropzone ${drag ? 'drag' : ''}`}
          onDragOver={(e) => { e.preventDefault(); setDrag(true) }}
          onDragLeave={() => setDrag(false)}
          onDrop={onDrop}
        >
          <strong>Arraste arquivos aqui para pré-classificar no Inbox</strong>
          <input ref={fileRef} type="file" accept=".md,.markdown,.txt,.vtt,.srt,.docx,.pdf" style={{ display: 'none' }}
            onChange={(e) => { const f = e.target.files?.[0]; if (f) importFile.mutate(f); e.target.value = '' }} />
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button type="button" style={btnPrimary} disabled={importFile.isPending} onClick={() => fileRef.current?.click()}>
              {importFile.isPending ? 'Importando…' : 'Escolher arquivo'}
            </button>
            <button type="button" style={btn} onClick={() => openCapture({ tab: 'create', projectId })}>+ Criar nota / ADR</button>
          </div>
        </div>
        <ErrorLine error={importFile.error} />
      </section>

      {/* 3. Conectores Externos (Plugáveis e Opcionais) */}
      <section style={panel} aria-labelledby="sb-src-ext">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, flexWrap: 'wrap' }}>
          <div>
            <h2 id="sb-src-ext" style={h2}>3. Conectores Externos (Opcionais)</h2>
            <p style={{ ...muted, margin: '4px 0 0' }}>Cada conector é isolado — nenhum bloqueia o Grafo, as pastas de repositório ou as importações.</p>
          </div>
          <button type="button" style={btn} onClick={() => setShowConfluence((v) => !v)}>
            {showConfluence ? 'Ocultar config Confluence' : `Configurar Confluence (${confState === 'ok' ? 'conectado' : 'opcional'})`}
          </button>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(280px, 1fr))', gap: 12 }}>
          <div style={{ padding: 14, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 8 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong>Confluence Cloud</strong>
              <span className={`sb-badge ${confState === 'ok' ? 'rag' : ''}`}>{confState === 'ok' ? 'Ativo' : 'Opcional'}</span>
            </div>
            <SourceFooter />
          </div>
          <div style={{ padding: 14, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 6 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong>Web Clipper / URLs</strong>
              <span className="sb-badge rag">Ativo</span>
            </div>
            <span style={{ ...muted, fontSize: 12.5 }}>Cole qualquer URL na gaveta <strong>Capturar</strong> para arquivar e revisar no Inbox.</span>
          </div>
          <div style={{ padding: 14, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 6 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong>Regras de Agente (Memórias)</strong>
              <span className="sb-badge auto">Unificado</span>
            </div>
            <span style={{ ...muted, fontSize: 12.5 }}>Regras curtas com orçamento de tokens aparecem no Grafo e em Explorar.</span>
            <div><button type="button" style={{ ...btn, minHeight: 28, fontSize: 12 }} onClick={() => navigate(withProject('/conhecimento/memorias'))}>Gerenciar Memórias</button></div>
          </div>
        </div>

        {showConfluence && (
          <div style={{ marginTop: 12 }}>
            <Base />
          </div>
        )}
      </section>
    </div>
  )
}
