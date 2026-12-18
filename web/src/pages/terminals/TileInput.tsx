import { memo, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError, get, post } from '../../api/client'
import { usePrompts } from '../../api/queries'
import type { KnowledgeBlock } from '../../api/knowledge'
import type { Project } from '../../api/types'
import { AGENT_IDS, slugify } from '../prompts/PromptDrawer'
import { draftFor, saveFreed, saveText } from './inputDrafts'
import { commandWarning, inputError, insertAt, promptsFor, replacedAll, sendInput } from './inputModel'
import { registerInput } from './inputRegistry'

// Barra de entrada do tile: o texto digitado vive aqui, em estado local, para
// que digitar não renderize o tile nem a página. O texto e o "Liberar entrada"
// também vão para inputDrafts: em pausa o tile desmonta a barra e, ao ligar de
// novo, ela volta com eles. O prompt escolhido (slug e prévia) não volta.

export interface TileInputProps {
  terminalId: string; agent: string; agentName: string
  cardKey: string; project: Project | null
  run: boolean        // terminal de `nobre run`
  simple: boolean
}

interface Attachment {
  id: string
  kind: 'image' | 'file' | 'repo'
  name: string
  path: string       // texto enviado ao agente (caminho absoluto ou @rel)
  previewUrl?: string
}

interface TerminalFileItem {
  rel: string
  path: string
  name: string
  size: number
}

const MAX_ROWS = 6
const btn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minHeight: 28, padding: '0 10px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const toolBtn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', gap: 4, minHeight: 24, padding: '0 8px', borderRadius: 6, border: '1px solid #2E3440', background: '#161A22', color: 'var(--text-2)', font: 'inherit', fontSize: 12, cursor: 'pointer' }
const footer: React.CSSProperties = { position: 'relative', display: 'flex', flexDirection: 'column', gap: 4, padding: '6px 30px 6px 8px', borderTop: '1px solid var(--border)', fontSize: 13 }
// Lista do # por cima do terminal, ancorada no rodapé: abrir não muda a altura
// do terminal (nem redimensiona o PTY no modo Interagir).
const popup: React.CSSProperties = {
  position: 'absolute', bottom: '100%', left: 8, right: 30, zIndex: 20, maxHeight: 160, overflowY: 'auto',
  margin: 0, padding: 0, listStyle: 'none', border: '1px solid #3A3F4B', borderRadius: 6, background: 'var(--surface, #14171D)',
}
const popoverBox: React.CSSProperties = {
  position: 'absolute', bottom: '100%', left: 8, right: 30, zIndex: 25,
  marginBottom: 4, padding: 10, border: '1px solid #3A3F4B', borderRadius: 8,
  background: 'var(--surface, #14171D)', boxShadow: '0 8px 24px rgba(0,0,0,.45)',
  display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 300, overflowY: 'auto',
}
const inputCtrl: React.CSSProperties = {
  font: 'inherit', fontSize: 12.5, padding: '5px 8px', borderRadius: 6,
  border: '1px solid #3A3F4B', background: 'var(--bg, #0E1015)', color: 'var(--text)',
}

const firstLine = (s: string) => s.split('\n')[0]

// Texto da barra vindo de um prompt: o aviso de card e de comando.
interface Preview { noCard: boolean; command: boolean }

type ActivePopover = null | 'prompts' | 'save-prompt' | 'files' | 'brain'

function readAsDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result ?? ''))
    reader.onerror = () => reject(new Error('Falha ao ler o arquivo.'))
    reader.readAsDataURL(file)
  })
}

function TileInputView(p: TileInputProps) {
  const qc = useQueryClient()
  const [freed, setFreed] = useState(() => draftFor(p.terminalId).freed)
  const [text, setTextState] = useState(() => draftFor(p.terminalId).text)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [closed, setClosed] = useState(false)   // lista do # fechada por Esc
  const [sel, setSel] = useState(0)
  const [pickError, setPickError] = useState('')
  const [preview, setPreview] = useState<Preview | null>(null)
  const [attachments, setAttachments] = useState<Attachment[]>([])
  const [uploading, setUploading] = useState(false)
  const [dragOver, setDragOver] = useState(false)

  // Popovers do composer (selecionar prompt, salvar prompt, selecionar arquivos)
  const [popover, setPopover] = useState<ActivePopover>(null)
  const [promptQuery, setPromptQuery] = useState('')
  const [saveName, setSaveName] = useState('')
  const [saveBody, setSaveBody] = useState('')
  const [saveScope, setSaveScope] = useState<'global' | 'project'>(() => (p.project ? 'project' : 'global'))
  const [saveBusy, setSaveBusy] = useState(false)
  const [saveErr, setSaveErr] = useState('')
  const [fileQuery, setFileQuery] = useState('')
  const [repoFiles, setRepoFiles] = useState<TerminalFileItem[]>([])
  const [filesLoading, setFilesLoading] = useState(false)
  const [filesErr, setFilesErr] = useState('')
  const [brainQuery, setBrainQuery] = useState('')
  const [brainBlocks, setBrainBlocks] = useState<KnowledgeBlock[]>([])
  const [brainLoading, setBrainLoading] = useState(false)
  const [brainErr, setBrainErr] = useState('')

  const prompts = usePrompts()
  const slug = useRef('')   // prompt escolhido, mandado junto com o envio
  const area = useRef<HTMLTextAreaElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const textRef = useRef(text)
  textRef.current = text
  const attachmentsRef = useRef(attachments)
  attachmentsRef.current = attachments
  const caret = useRef<number | null>(null) // cursor a aplicar depois do próximo render
  const busy = useRef(false)
  const pickSeq = useRef(0)
  const pickRef = useRef<(slug: string) => void>(() => {})
  const bar = !p.run || freed
  const setText = (v: string) => { saveText(p.terminalId, v); setTextState(v) }

  // Registro para a paleta e a lista do #: só enquanto a barra existe.
  useEffect(() => {
    if (!bar) return
    const focus = () => area.current?.focus()
    return registerInput(p.terminalId, {
      insert(piece) {
        const el = area.current
        const cur = textRef.current
        const start = el?.selectionStart ?? cur.length
        const end = el?.selectionEnd ?? cur.length
        pickSeq.current++
        // Inserir sobre o texto todo selecionado troca o prompt escolhido.
        if (slug.current !== '' && start === 0 && end === cur.length) { slug.current = ''; setPreview(null) }
        const r = insertAt(cur, start, end, piece)
        caret.current = r.caret
        setText(r.text)
        setError('')
        focus()
      },
      pickPrompt: (s) => pickRef.current(s),
      focus,
      getText: () => textRef.current,
    })
  }, [p.terminalId, bar])

  useLayoutEffect(() => {
    if (caret.current === null) return
    area.current?.setSelectionRange(caret.current, caret.current)
    caret.current = null
  }, [text])

  // Busca de arquivos do diretório do terminal quando o popover de arquivos está aberto.
  useEffect(() => {
    if (popover !== 'files') return
    let alive = true
    const timer = setTimeout(async () => {
      setFilesLoading(true)
      setFilesErr('')
      try {
        const qs = fileQuery.trim() ? `?q=${encodeURIComponent(fileQuery.trim())}` : ''
        const res = await get<{ dir: string; files: TerminalFileItem[] }>(`/api/terminals/${encodeURIComponent(p.terminalId)}/files${qs}`)
        if (alive) setRepoFiles(Array.isArray(res?.files) ? res.files : [])
      } catch {
        if (alive) setFilesErr('Não foi possível listar os arquivos do terminal.')
      } finally {
        if (alive) setFilesLoading(false)
      }
    }, fileQuery.trim() ? 140 : 0)
    return () => { alive = false; clearTimeout(timer) }
  }, [popover, fileQuery, p.terminalId])

  // Busca blocos verificados do Second Brain quando o popover @brain está aberto.
  useEffect(() => {
    if (popover !== 'brain') return
    const q = brainQuery.trim()
    if (!q) {
      setBrainBlocks([])
      setBrainErr('')
      setBrainLoading(false)
      return
    }
    let alive = true
    const timer = setTimeout(async () => {
      setBrainLoading(true)
      setBrainErr('')
      try {
        const qs = new URLSearchParams({ q })
        if (p.project?.id) qs.set('project', String(p.project.id))
        const res = await get<KnowledgeBlock[]>(`/api/knowledge/blocks?${qs}`)
        if (alive) setBrainBlocks(Array.isArray(res) ? res : [])
      } catch {
        if (alive) setBrainErr('Não foi possível consultar o Second Brain.')
      } finally {
        if (alive) setBrainLoading(false)
      }
    }, 160)
    return () => { alive = false; clearTimeout(timer) }
  }, [popover, brainQuery, p.project?.id])

  // Limpa aviso efêmero depois de alguns segundos.
  useEffect(() => {
    if (!notice) return
    const t = setTimeout(() => setNotice(''), 3500)
    return () => clearTimeout(t)
  }, [notice])

  // Renderiza o prompt para o card do tile e troca o texto da barra.
  const pick = async (s: string) => {
    const seq = ++pickSeq.current
    setPickError('')
    let noCard = p.cardKey === ''
    try {
      let r: { text: string }
      try {
        r = await post<{ text: string }>('/api/prompts/' + s + '/render', { card: p.cardKey })
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 404 && p.cardKey !== '')) throw e
        noCard = true
        r = await post<{ text: string }>('/api/prompts/' + s + '/render', { card: '' })
      }
      if (seq !== pickSeq.current) return
      slug.current = s
      caret.current = r.text.length
      setText(r.text)
      setClosed(true)
      setPopover(null)
      setSel(0)
      setError('')
      setPreview({ noCard, command: commandWarning(r.text) })
      area.current?.focus()
    } catch (e) {
      if (seq !== pickSeq.current) return
      const unknown = e instanceof ApiError && e.status === 422 ? (e.body as { unknown?: string[] } | null)?.unknown : undefined
      setPickError(unknown?.length ? 'Variável desconhecida: ' + unknown.map((v) => '{{' + v + '}}').join(', ') : 'Não foi possível carregar o prompt.')
    }
  }
  pickRef.current = (s) => { void pick(s) }

  const clear = () => {
    pickSeq.current++
    slug.current = ''
    setText('')
    setClosed(false)
    setPreview(null)
    setPickError('')
    area.current?.focus()
  }

  const uploadFiles = async (files: File[]) => {
    if (files.length === 0) return
    setUploading(true)
    setError('')
    try {
      for (const file of files) {
        const dataUrl = await readAsDataURL(file)
        const name = file.name || (file.type.startsWith('image/') ? `imagem.${file.type.split('/')[1] || 'png'}` : 'anexo')
        const res = await post<{ path: string; name: string; kind: 'image' | 'file'; mime: string }>(
          `/api/terminals/${encodeURIComponent(p.terminalId)}/attachments`,
          { name, mime: file.type, data_base64: dataUrl },
        )
        const att: Attachment = {
          id: `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
          kind: res.kind === 'image' ? 'image' : 'file',
          name: res.name || name,
          path: res.path,
          previewUrl: res.kind === 'image' ? dataUrl : undefined,
        }
        setAttachments((prev) => [...prev, att])
      }
      setPopover(null)
      area.current?.focus()
    } catch (e) {
      const msg = e instanceof ApiError && e.status === 413
        ? 'Arquivo grande demais (máximo 15 MB).'
        : 'Não foi possível anexar o arquivo.'
      setError(msg)
    } finally {
      setUploading(false)
    }
  }

  const attachRepoFile = (f: TerminalFileItem) => {
    const refPath = '@' + f.rel
    setAttachments((prev) => (prev.some((a) => a.path === refPath) ? prev : [
      ...prev,
      { id: `repo-${f.rel}`, kind: 'repo', name: f.rel, path: refPath },
    ]))
    setPopover(null)
    area.current?.focus()
  }

  const removeAttachment = (id: string) => {
    setAttachments((prev) => prev.filter((a) => a.id !== id))
    area.current?.focus()
  }

  const openSavePrompt = () => {
    setSaveName('')
    setSaveBody(textRef.current)
    setSaveScope(p.project ? 'project' : 'global')
    setSaveErr('')
    setPopover('save-prompt')
  }

  const submitSavePrompt = async () => {
    const name = saveName.trim()
    const body = saveBody.trim()
    if (!name) { setSaveErr('Informe um nome para o prompt.'); return }
    if (!body) { setSaveErr('O texto do prompt não pode ficar vazio.'); return }
    setSaveBusy(true)
    setSaveErr('')
    const baseSlug = slugify(name)
    const tryCreate = async (s: string) => post<{ slug: string }>('/api/prompts', {
      name,
      slug: s,
      tag: '',
      description: '',
      body,
      agents: [...AGENT_IDS],
      project_id: saveScope === 'project' && p.project ? p.project.id : null,
      is_default_handoff: false,
    })
    try {
      let created: { slug: string }
      try {
        created = await tryCreate(baseSlug)
      } catch (e) {
        if (e instanceof ApiError && e.status === 409) {
          const suffix = '-' + String(Date.now()).slice(-4)
          created = await tryCreate((baseSlug.slice(0, 40 - suffix.length).replace(/-+$/, '') || 'prompt') + suffix)
        } else {
          throw e
        }
      }
      qc.invalidateQueries({ queryKey: ['prompts'] })
      setPopover(null)
      setNotice(`Prompt salvo (#${created.slug})`)
      area.current?.focus()
    } catch (e) {
      setSaveErr(e instanceof ApiError && e.message ? e.message : 'Não foi possível salvar o prompt.')
    } finally {
      setSaveBusy(false)
    }
  }

  const send = async () => {
    const t = textRef.current
    const atts = attachmentsRef.current
    if (busy.current || (t.trim() === '' && atts.length === 0)) return
    const payload = atts.length === 0
      ? t
      : [atts.map((a) => a.path).join('\n'), t.trim()].filter(Boolean).join('\n')
    busy.current = true
    pickSeq.current++ // render em andamento não vale mais depois do envio
    setPending(true)
    try {
      await sendInput(p.terminalId, payload, slug.current)
      slug.current = ''
      setPreview(null)
      setAttachments([])
      // Só esvazia se nada foi digitado enquanto o envio estava pendente. Pelo
      // rascunho: a barra pode ter desmontado (pausa) durante o envio.
      if (draftFor(p.terminalId).text === t) { setText(''); setClosed(false) }
      setError('')
      area.current?.focus()
    } catch (e) {
      setError(inputError(e))
    } finally {
      busy.current = false
      setPending(false)
    }
  }

  if (!bar) {
    return (
      <div data-testid="tile-input" style={{ ...footer, flexDirection: 'row', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <span style={{ color: 'var(--text-2)' }}>Sessão do nobre run: você só assiste.</span>
        <button type="button" style={btn} onClick={() => { saveFreed(p.terminalId); setFreed(true) }}>Liberar entrada</button>
      </div>
    )
  }

  const open = text.startsWith('#') && !closed
  const found = open ? promptsFor(prompts.data ?? [], p.agent, p.project, text.slice(1)) : []
  const pickerPrompts = popover === 'prompts' ? promptsFor(prompts.data ?? [], p.agent, p.project, promptQuery) : []
  const rows = Math.min(MAX_ROWS, Math.max(1, text.split('\n').length))
  const canSend = !pending && !uploading && (text.trim() !== '' || attachments.length > 0)

  return (
    <div
      data-testid="tile-input"
      style={{
        ...footer,
        background: dragOver ? 'rgba(57, 135, 229, 0.08)' : undefined,
        outline: dragOver ? '1px dashed #4E6AA8' : undefined,
      }}
      onDragOver={(e) => {
        if (e.dataTransfer?.types?.includes('Files')) {
          e.preventDefault()
          setDragOver(true)
        }
      }}
      onDragLeave={() => setDragOver(false)}
      onDrop={(e) => {
        setDragOver(false)
        const dropped = Array.from(e.dataTransfer?.files ?? [])
        if (dropped.length > 0) {
          e.preventDefault()
          void uploadFiles(dropped)
        }
      }}
    >
      <input
        ref={fileInputRef}
        type="file"
        multiple
        aria-label="Escolher arquivos do computador"
        style={{ display: 'none' }}
        onChange={(e) => {
          const picked = Array.from(e.target.files ?? [])
          e.target.value = ''
          if (picked.length > 0) void uploadFiles(picked)
        }}
      />

      {open && (found.length > 0 ? (
        <ul role="listbox" aria-label="Prompts salvos" style={popup}>
          {found.map((x, i) => (
            <li key={x.id} role="option" aria-selected={i === sel} onMouseDown={(e) => e.preventDefault()} onClick={() => void pick(x.slug)}
              style={{ padding: '4px 8px', cursor: 'pointer', background: i === sel ? 'var(--bg-2, #2A2F3A)' : 'transparent' }}>
              <strong>{x.name}</strong>{' '}
              <span style={{ color: 'var(--text-2)' }}>{firstLine(x.description || x.body)}</span>
            </li>
          ))}
        </ul>
      ) : (
        <p style={{ ...popup, padding: '4px 8px', color: 'var(--text-2)' }}>Nenhum prompt com “{text.slice(1)}”.</p>
      ))}

      {/* Popover: Selecionar prompt */}
      {popover === 'prompts' && (
        <div
          role="dialog"
          aria-label="Selecionar prompt"
          style={popoverBox}
          onKeyDown={(e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setPopover(null); area.current?.focus() } }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <input
              autoFocus
              aria-label="Filtrar prompts"
              placeholder="Filtrar prompts…"
              value={promptQuery}
              onChange={(e) => setPromptQuery(e.target.value)}
              style={{ ...inputCtrl, flex: 1 }}
            />
            <button type="button" style={{ ...toolBtn, color: 'var(--ok)', borderColor: '#24502C' }} onClick={openSavePrompt}>+ Salvar prompt</button>
            <button type="button" aria-label="Fechar prompts" style={toolBtn} onClick={() => setPopover(null)}>×</button>
          </div>
          {pickerPrompts.length === 0 ? (
            <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Nenhum prompt encontrado.</span>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              {pickerPrompts.slice(0, 20).map((pr) => (
                <button
                  key={pr.id}
                  type="button"
                  onClick={() => void pick(pr.slug)}
                  style={{
                    display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8,
                    textAlign: 'left', padding: '5px 8px', borderRadius: 6, border: 0,
                    background: 'transparent', color: 'var(--text)', font: 'inherit', fontSize: 12.5, cursor: 'pointer',
                  }}
                >
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    <strong>{pr.name}</strong>{' '}
                    <span style={{ color: 'var(--text-2)' }}>{firstLine(pr.description || pr.body)}</span>
                  </span>
                  <span className="mono" style={{ fontSize: 11, color: 'var(--text-2)', flexShrink: 0 }}>#{pr.slug}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Popover: Salvar prompt diretamente */}
      {popover === 'save-prompt' && (
        <div
          role="dialog"
          aria-label="Salvar prompt"
          style={popoverBox}
          onKeyDown={(e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setPopover(null); area.current?.focus() } }}
        >
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <strong style={{ fontSize: 13 }}>Salvar prompt diretamente</strong>
            <button type="button" aria-label="Fechar salvar prompt" style={toolBtn} onClick={() => setPopover(null)}>×</button>
          </div>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            <input
              autoFocus
              aria-label="Nome do prompt"
              placeholder="Nome do prompt (ex.: Revisar PR)"
              value={saveName}
              onChange={(e) => { setSaveName(e.target.value); setSaveErr('') }}
              style={{ ...inputCtrl, flex: '1 1 180px' }}
            />
            {p.project && (
              <select
                aria-label="Escopo do prompt"
                value={saveScope}
                onChange={(e) => setSaveScope(e.target.value as 'global' | 'project')}
                style={inputCtrl}
              >
                <option value="project">Projeto: {p.project.name}</option>
                <option value="global">Global</option>
              </select>
            )}
          </div>
          <textarea
            aria-label="Texto do prompt"
            placeholder="Conteúdo do prompt…"
            rows={3}
            value={saveBody}
            onChange={(e) => { setSaveBody(e.target.value); setSaveErr('') }}
            style={{ ...inputCtrl, resize: 'vertical' }}
          />
          {saveErr && <span role="alert" style={{ fontSize: 12, color: 'var(--err)' }}>{saveErr}</span>}
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
            <span className="mono" style={{ fontSize: 11, color: 'var(--text-2)' }}>
              {saveName.trim() ? `#${slugify(saveName)}` : ''}
            </span>
            <div style={{ display: 'flex', gap: 6 }}>
              <button type="button" style={toolBtn} onClick={() => setPopover(null)}>Cancelar</button>
              <button
                type="button"
                disabled={saveBusy}
                style={{ ...toolBtn, background: 'var(--accent, #3987E5)', borderColor: 'transparent', color: '#fff', fontWeight: 600 }}
                onClick={() => void submitSavePrompt()}
              >
                {saveBusy ? 'Salvando…' : 'Salvar'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Popover: Selecionar arquivos do diretório ou do computador */}
      {popover === 'files' && (
        <div
          role="dialog"
          aria-label="Selecionar arquivos"
          style={popoverBox}
          onKeyDown={(e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setPopover(null); area.current?.focus() } }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <input
              autoFocus
              aria-label="Buscar arquivo do projeto"
              placeholder="Buscar arquivo no diretório…"
              value={fileQuery}
              onChange={(e) => setFileQuery(e.target.value)}
              style={{ ...inputCtrl, flex: 1 }}
            />
            <button
              type="button"
              style={{ ...toolBtn, color: 'var(--text)', borderColor: '#4E6AA8' }}
              onClick={() => fileInputRef.current?.click()}
            >
              Do computador…
            </button>
            <button type="button" aria-label="Fechar arquivos" style={toolBtn} onClick={() => setPopover(null)}>×</button>
          </div>
          {filesErr && <span role="alert" style={{ fontSize: 12, color: 'var(--err)' }}>{filesErr}</span>}
          {!filesErr && filesLoading && <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Carregando arquivos…</span>}
          {!filesErr && !filesLoading && repoFiles.length === 0 && (
            <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Nenhum arquivo encontrado.</span>
          )}
          {!filesErr && repoFiles.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              {repoFiles.map((f) => (
                <button
                  key={f.rel}
                  type="button"
                  onClick={() => attachRepoFile(f)}
                  style={{
                    display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8,
                    textAlign: 'left', padding: '4px 8px', borderRadius: 6, border: 0,
                    background: 'transparent', color: 'var(--text)', font: 'inherit', fontSize: 12.5, cursor: 'pointer',
                  }}
                >
                  <span className="mono" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{f.rel}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Popover: inserir bloco verificado do Second Brain (@brain) */}
      {popover === 'brain' && (
        <div role="dialog" aria-label="Inserir do Second Brain" style={popoverBox}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
            <strong style={{ fontSize: 12.5 }}>✦ Second Brain (@brain)</strong>
            <button type="button" style={{ ...toolBtn, minHeight: 22, padding: '0 6px' }} onClick={() => setPopover(null)}>Fechar</button>
          </div>
          <input
            aria-label="Buscar no Second Brain"
            autoFocus
            placeholder="Digite um termo (ex.: webhook, auth, ADR)…"
            value={brainQuery}
            onChange={(e) => setBrainQuery(e.target.value)}
            style={inputCtrl}
          />
          {brainErr && <p style={{ margin: 0, fontSize: 12, color: 'var(--err)' }}>{brainErr}</p>}
          {!brainQuery.trim() ? (
            <p style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>Busque blocos ativos/verificados. Itens "Só humano" e do Inbox nunca aparecem aqui.</p>
          ) : brainLoading ? (
            <p style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>Buscando no Second Brain…</p>
          ) : brainBlocks.length === 0 ? (
            <p style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>Nenhum bloco verificado encontrado para "{brainQuery}".</p>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              {brainBlocks.map((b) => (
                <button
                  key={b.id}
                  type="button"
                  onClick={() => {
                    const snippet = `[Second Brain · ${b.doc_title}${b.section_path ? ` › ${b.section_path}` : ''}]\n${b.text}\n`
                    const cur = textRef.current
                    const sep = cur === '' || cur.endsWith('\n') ? '' : '\n\n'
                    setText(cur + sep + snippet)
                    setPopover(null)
                    setNotice(`Bloco "${b.doc_title}" inserido no rascunho.`)
                    area.current?.focus()
                  }}
                  style={{ ...btn, justifyContent: 'flex-start', alignItems: 'flex-start', flexDirection: 'column', gap: 2, padding: '6px 8px', textAlign: 'left', fontSize: 12 }}
                >
                  <span style={{ fontWeight: 600, color: '#ddd6fe' }}>{b.doc_title}{b.section_path ? ` · ${b.section_path}` : ''}</span>
                  <span style={{ fontSize: 11.5, color: 'var(--text-2)', overflow: 'hidden', textOverflow: 'ellipsis', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical' }}>
                    {b.text}
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Chips de imagens coladas e arquivos selecionados */}
      {attachments.length > 0 && (
        <div aria-label="Anexos" style={{ display: 'flex', flexWrap: 'wrap', gap: 6, paddingBottom: 2 }}>
          {attachments.map((att) => (
            <span
              key={att.id}
              data-testid="anexo-chip"
              style={{
                display: 'inline-flex', alignItems: 'center', gap: 6,
                padding: '3px 6px', borderRadius: 6,
                border: '1px solid #3A3F4B', background: '#161A22', fontSize: 12, maxWidth: 280,
              }}
            >
              {att.previewUrl && (
                <img src={att.previewUrl} alt={att.name} style={{ width: 22, height: 22, objectFit: 'cover', borderRadius: 4, flexShrink: 0 }} />
              )}
              <span className="mono" title={att.path} style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {att.name}
              </span>
              <button
                type="button"
                aria-label={`Remover anexo ${att.name}`}
                onClick={() => removeAttachment(att.id)}
                style={{ border: 0, background: 'transparent', color: 'var(--text-2)', cursor: 'pointer', padding: '0 2px', font: 'inherit' }}
              >
                ×
              </button>
            </span>
          ))}
        </div>
      )}

      <div style={{ display: 'flex', gap: 6, alignItems: 'flex-end' }}>
        <textarea
          ref={area}
          aria-label={'Enviar ao agente ' + p.agentName}
          placeholder="Enviar ao agente…  # prompts salvos"
          rows={rows}
          value={text}
          onPaste={(e) => {
            const items = Array.from(e.clipboardData?.items ?? [])
            const imgFiles = items
              .filter((it) => it.kind === 'file' && it.type.startsWith('image/'))
              .map((it) => it.getAsFile())
              .filter((f): f is File => f !== null)
            const fallbackFiles = imgFiles.length > 0
              ? imgFiles
              : Array.from(e.clipboardData?.files ?? []).filter((f) => f.type.startsWith('image/'))
            if (fallbackFiles.length > 0) {
              e.preventDefault()
              void uploadFiles(fallbackFiles)
            }
          }}
          onChange={(e) => {
            const v = e.target.value
            pickSeq.current++ // edição à mão invalida o render em andamento
            setText(v)
            setError('')
            setPickError('')
            setSel(0)
            if (!v.startsWith('#') || v === '') setClosed(false)
            // Trocou o texto todo (ou apagou): já não é o prompt escolhido.
            if (v === '' || (slug.current !== '' && replacedAll(textRef.current, v))) {
              slug.current = ''
              setPreview(null)
              setClosed(false)
            }
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return
            if (popover !== null && e.key === 'Escape') {
              e.preventDefault()
              setPopover(null)
              return
            }
            if (open) {
              if (e.key === 'Escape') { e.preventDefault(); setClosed(true); return }
              if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault()
                if (found.length) setSel((i) => (i + (e.key === 'ArrowDown' ? 1 : found.length - 1)) % found.length)
                return
              }
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                if (found[sel]) void pick(found[sel].slug)
                return
              }
            }
            if (e.key !== 'Enter' || e.shiftKey) return
            e.preventDefault()
            void send()
          }}
          style={{ flex: 1, minWidth: 0, resize: 'none', padding: '4px 8px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'var(--bg)', color: 'var(--text)', font: 'inherit' }}
        />
        <button type="button" style={btn} disabled={!canSend} onClick={() => void send()}>Enviar</button>
      </div>

      {!p.simple && (
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, paddingTop: 2 }}>
          <button
            type="button"
            aria-expanded={popover === 'prompts'}
            style={{ ...toolBtn, borderColor: popover === 'prompts' ? '#4E6AA8' : '#2E3440', color: popover === 'prompts' ? 'var(--text)' : 'var(--text-2)' }}
            onClick={() => { setPromptQuery(''); setPopover((cur) => (cur === 'prompts' ? null : 'prompts')) }}
          >
            # Prompts
          </button>
          <button
            type="button"
            aria-expanded={popover === 'save-prompt'}
            style={{ ...toolBtn, borderColor: popover === 'save-prompt' ? '#4E6AA8' : '#2E3440', color: popover === 'save-prompt' ? 'var(--text)' : 'var(--text-2)' }}
            onClick={() => (popover === 'save-prompt' ? setPopover(null) : openSavePrompt())}
          >
            Salvar prompt
          </button>
          <button
            type="button"
            aria-expanded={popover === 'files'}
            style={{ ...toolBtn, borderColor: popover === 'files' ? '#4E6AA8' : '#2E3440', color: popover === 'files' ? 'var(--text)' : 'var(--text-2)' }}
            onClick={() => { setFileQuery(''); setPopover((cur) => (cur === 'files' ? null : 'files')) }}
          >
            Arquivos
          </button>
          <button
            type="button"
            aria-expanded={popover === 'brain'}
            style={{ ...toolBtn, borderColor: popover === 'brain' ? '#8b5cf6' : '#2E3440', color: popover === 'brain' ? '#ddd6fe' : 'var(--text-2)' }}
            onClick={() => { setBrainQuery(''); setPopover((cur) => (cur === 'brain' ? null : 'brain')) }}
          >
            ✦ @brain
          </button>
          <button
            type="button"
            style={toolBtn}
            title="Ou cole uma imagem direto com Ctrl+V"
            onClick={() => fileInputRef.current?.click()}
          >
            Anexar imagem/arquivo
          </button>
          {uploading && <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Anexando…</span>}
          {notice && <span role="status" style={{ fontSize: 12, color: 'var(--ok)' }}>{notice}</span>}
          <span style={{ fontSize: 12, color: 'var(--text-2)', marginLeft: 'auto' }}>/ @ vão direto ao agente · # prompts · Ctrl K buscar</span>
        </div>
      )}

      {preview && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 2, fontSize: 12, color: 'var(--text-2)' }}>
          <span>Prévia: o agente vai receber este texto. Edite antes de enviar. <button type="button" style={{ ...btn, minHeight: 22, padding: '0 6px' }} onClick={clear}>Limpar</button></span>
          {preview.noCard && <span>Sem card: as variáveis do card ficaram vazias.</span>}
          {preview.command && <span>O agente pode tratar o primeiro caractere como comando.</span>}
        </div>
      )}
      {pickError && <p role="alert" style={{ margin: 0, fontSize: 12, color: 'var(--err)' }}>{pickError}</p>}
      {error && <p role="alert" style={{ margin: 0, fontSize: 12, color: 'var(--err)' }}>{error}</p>}
    </div>
  )
}

export const TileInput = memo(TileInputView)
