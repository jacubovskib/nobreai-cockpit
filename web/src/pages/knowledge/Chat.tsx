import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { del, patch, post } from '../../api/client'
import {
  DOC_KIND_META,
  hhmm,
  useKnowledgeThread,
  useKnowledgeThreads,
  type KnowledgeBlock,
  type KnowledgeRender,
  type KnowledgeThread,
  type KnowledgeThreadMessage,
  type KnowledgeThreadScopes,
} from '../../api/knowledge'
import { customTitle, isLive, useTerminals, type TerminalInfo } from '../../api/terminals'
import { useProjectFilter } from '../../app/project'
import { draftFor, saveText } from '../terminals/inputDrafts'
import { ErrorLine, btn, btnPrimary, input, muted } from '../card/shared'
import { openPackDrawer } from './captureStore'
import { addToPack } from './packStore'

const SCOPE_KINDS = [
  { id: 'adr', label: '@Tipo:ADR' },
  { id: 'reuniao', label: '@Tipo:Reunião' },
  { id: 'spec', label: '@Tipo:Spec' },
  { id: 'regra', label: '@Tipo:Regra' },
  { id: 'nota', label: '@Tipo:Nota' },
  { id: 'externo', label: '@Tipo:Externo' },
]

const AGENTS = [
  { id: 'local', label: 'Busca local (0 tokens)' },
  { id: 'claude', label: 'Claude' },
  { id: 'codex', label: 'Codex' },
  { id: 'kiro', label: 'Kiro' },
  { id: 'agy', label: 'Agy' },
]

const termLabel = (t: TerminalInfo) => customTitle(t) || [t.card_key, t.agent].filter(Boolean).join(' · ') || t.id

function renderCitedText(
  text: string,
  citations: { n: number; block_id: number }[],
  onCite: (blockId: number, n: number) => void,
) {
  const map = new Map<number, number>()
  for (const c of citations) map.set(c.n, c.block_id)

  const parts = text.split(/(\[\d+\])/g)
  return parts.map((part, idx) => {
    const m = /^\[(\d+)\]$/.exec(part)
    if (m) {
      const n = Number(m[1])
      const bid = map.get(n)
      if (bid !== undefined) {
        return (
          <button
            key={idx}
            type="button"
            onClick={() => onCite(bid, n)}
            title={`Abrir fonte [${n}]`}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              padding: '0 6px',
              margin: '0 2px',
              height: 20,
              borderRadius: 6,
              border: '1px solid rgba(139,92,246,0.45)',
              background: 'rgba(139,92,246,0.16)',
              color: '#ddd6fe',
              fontSize: 11.5,
              fontWeight: 600,
              cursor: 'pointer',
              verticalAlign: 'baseline',
            }}
          >
            [{n}]
          </button>
        )
      }
    }
    return <span key={idx}>{part}</span>
  })
}

export function Chat() {
  const { projectId } = useProjectFilter()
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const qc = useQueryClient()

  const threadsQ = useKnowledgeThreads(projectId)
  const threads = threadsQ.data ?? []

  const [activeId, setActiveId] = useState<number | null>(null)
  const [sidebarOpen, setSidebarOpen] = useState(true)
  const [draft, setDraft] = useState('')
  const [agent, setAgent] = useState('local')
  const [scopes, setScopes] = useState<KnowledgeThreadScopes>({})
  const [citedBlock, setCitedBlock] = useState<{ n: number; block: KnowledgeBlock } | null>(null)
  const [notice, setNotice] = useState('')
  const [selectedTerm, setSelectedTerm] = useState('')
  const messagesEndRef = useRef<HTMLDivElement>(null)

  const terminalsQ = useTerminals()
  const liveTerminals = (terminalsQ.data ?? []).filter(isLive)
  const targetTerm = liveTerminals.find((t) => t.id === selectedTerm) ?? liveTerminals[0]

  // Sincroniza ?q= e ?doc= vindos do Grafo ("Perguntar sobre esta órbita")
  useEffect(() => {
    const q = searchParams.get('q')
    const docParam = searchParams.get('doc')
    if (q) setDraft(q)
    if (docParam) {
      const ids = docParam.split(',').map((s) => Number(s.trim())).filter((n) => Number.isFinite(n) && n > 0)
      if (ids.length > 0) {
        setScopes((prev) => ({ ...prev, doc_ids: ids }))
      }
    }
    if (q || docParam) {
      const next = new URLSearchParams(searchParams)
      next.delete('q')
      next.delete('doc')
      setSearchParams(next, { replace: true })
    }
  }, [searchParams, setSearchParams])

  // Seleciona a primeira thread se nenhuma estiver ativa
  useEffect(() => {
    if (activeId === null && threads.length > 0) {
      setActiveId(threads[0].id)
    } else if (activeId !== null && threads.length > 0 && !threads.some((t) => t.id === activeId)) {
      setActiveId(threads[0].id)
    }
  }, [activeId, threads])

  const detailQ = useKnowledgeThread(activeId)
  const activeThread = detailQ.data?.thread ?? null
  const messages = detailQ.data?.messages ?? []
  const blocksMap = detailQ.data?.blocks ?? {}

  useEffect(() => {
    if (activeThread) {
      setAgent(activeThread.agent || 'local')
      setScopes(activeThread.scopes ?? {})
    }
  }, [activeThread?.id])

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView?.({ behavior: 'smooth' })
  }, [messages.length])

  const createThreadMut = useMutation({
    mutationFn: (payload: { project_id: number | null; title?: string; agent: string; scopes: KnowledgeThreadScopes }) =>
      post<KnowledgeThread>('/api/knowledge/threads', payload),
    onSuccess: (t) => {
      qc.invalidateQueries({ queryKey: ['knowledge', 'threads'] })
      setActiveId(t.id)
      setCitedBlock(null)
    },
  })

  const updateThreadMut = useMutation({
    mutationFn: (payload: { id: number; agent?: string; scopes?: KnowledgeThreadScopes }) =>
      patch<KnowledgeThread>(`/api/knowledge/threads/${payload.id}`, { agent: payload.agent, scopes: payload.scopes }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['knowledge', 'threads'] })
      if (activeId) qc.invalidateQueries({ queryKey: ['knowledge', 'thread', activeId] })
    },
  })

  const deleteThreadMut = useMutation({
    mutationFn: (id: number) => del(`/api/knowledge/threads/${id}`),
    onSuccess: (_r, id) => {
      qc.invalidateQueries({ queryKey: ['knowledge', 'threads'] })
      if (activeId === id) {
        setActiveId(null)
        setCitedBlock(null)
      }
    },
  })

  const sendMut = useMutation({
    mutationFn: async (content: string) => {
      let tid = activeId
      if (tid === null) {
        const created = await post<KnowledgeThread>('/api/knowledge/threads', {
          project_id: projectId,
          title: content.slice(0, 60),
          agent,
          scopes,
        })
        tid = created.id
        setActiveId(created.id)
      }
      return post(`/api/knowledge/threads/${tid}/messages`, { content, agent, scopes })
    },
    onSuccess: () => {
      setDraft('')
      qc.invalidateQueries({ queryKey: ['knowledge', 'threads'] })
      if (activeId !== null) qc.invalidateQueries({ queryKey: ['knowledge', 'thread', activeId] })
    },
  })

  const saveNoteMut = useMutation({
    mutationFn: async (msg: KnowledgeThreadMessage) => {
      const docIds = Array.from(
        new Set(msg.block_ids.map((bid) => blocksMap[bid]?.document_id).filter((x): x is number => typeof x === 'number')),
      )
      return post('/api/knowledge/documents', {
        title: `Síntese: ${activeThread?.title || 'Conversa Second Brain'}`,
        doc_kind: 'nota',
        agent_visibility: 'rag',
        project_id: projectId,
        body: msg.content,
        tags: ['conversar', 'sintese'],
        link_to_doc_ids: docIds,
      })
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['knowledge'] })
      setNotice('Resposta salva como Nota ativa no Second Brain e conectada às fontes.')
    },
  })

  const sendToTerminal = async (msg: KnowledgeThreadMessage) => {
    if (msg.block_ids.length === 0) return
    try {
      const rendered = await post<KnowledgeRender>('/api/knowledge/render', {
        name: activeThread?.title || 'Contexto Conversar',
        block_ids: msg.block_ids,
      })
      if (targetTerm) {
        const prev = draftFor(targetTerm.id).text
        saveText(targetTerm.id, prev + (prev ? '\n\n' : '') + rendered.text)
        navigate(`/terminals?id=${encodeURIComponent(targetTerm.id)}`)
      } else {
        await navigator.clipboard?.writeText(rendered.text)
        setNotice('Sem terminal ativo — fontes copiadas para a área de transferência.')
      }
    } catch {
      setNotice('Não foi possível preparar o texto das fontes.')
    }
  }

  const toggleKind = (kind: string) => {
    const cur = scopes.kinds ?? []
    const nextKinds = cur.includes(kind) ? cur.filter((k) => k !== kind) : [...cur, kind]
    const nextScopes: KnowledgeThreadScopes = { ...scopes, kinds: nextKinds }
    setScopes(nextScopes)
    if (activeId !== null) updateThreadMut.mutate({ id: activeId, scopes: nextScopes })
  }

  const clearDocScope = () => {
    const nextScopes: KnowledgeThreadScopes = { ...scopes, doc_ids: [] }
    setScopes(nextScopes)
    if (activeId !== null) updateThreadMut.mutate({ id: activeId, scopes: nextScopes })
  }

  const changeAgent = (nextAgent: string) => {
    setAgent(nextAgent)
    if (activeId !== null) updateThreadMut.mutate({ id: activeId, agent: nextAgent })
  }

  const submit = () => {
    const trimmed = draft.trim()
    if (trimmed.length < 2 || sendMut.isPending) return
    setNotice('')
    sendMut.mutate(trimmed)
  }

  return (
    <div style={{ display: 'flex', height: 'calc(100vh - 118px)', minHeight: 520, overflow: 'hidden', background: 'var(--bg-0)' }}>
      {/* Sidebar colapsável de threads */}
      {sidebarOpen && (
        <aside
          aria-label="Conversas do Second Brain"
          style={{
            width: 268,
            flexShrink: 0,
            borderRight: '1px solid var(--border-1)',
            background: 'var(--bg-1)',
            display: 'flex',
            flexDirection: 'column',
            minHeight: 0,
          }}
        >
          <div style={{ padding: '12px 14px', borderBottom: '1px solid var(--border-1)', display: 'flex', gap: 8, alignItems: 'center' }}>
            <button
              type="button"
              style={{ ...btnPrimary, flex: 1, minHeight: 32, fontSize: 12.5 }}
              onClick={() => createThreadMut.mutate({ project_id: projectId, title: 'Nova conversa', agent, scopes: {} })}
              disabled={createThreadMut.isPending}
            >
              + Nova conversa
            </button>
            <button
              type="button"
              style={{ ...btn, minHeight: 32, padding: '0 8px' }}
              title="Recolher lista"
              onClick={() => setSidebarOpen(false)}
            >
              ‹
            </button>
          </div>
          <div style={{ flex: 1, overflowY: 'auto', padding: 8, display: 'flex', flexDirection: 'column', gap: 4 }}>
            {threads.length === 0 ? (
              <p style={{ ...muted, fontSize: 12.5, padding: '14px 8px', textAlign: 'center' }}>
                Nenhuma conversa ainda. Faça sua primeira pergunta ao lado.
              </p>
            ) : (
              threads.map((t) => {
                const isSel = t.id === activeId
                return (
                  <div
                    key={t.id}
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      gap: 6,
                      padding: '8px 10px',
                      borderRadius: 8,
                      border: `1px solid ${isSel ? 'rgba(139,92,246,0.45)' : 'transparent'}`,
                      background: isSel ? 'rgba(139,92,246,0.12)' : 'transparent',
                      cursor: 'pointer',
                    }}
                    onClick={() => { setActiveId(t.id); setCitedBlock(null) }}
                  >
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ fontSize: 13, fontWeight: isSel ? 600 : 500, color: 'var(--text-1)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                        {t.title}
                      </div>
                      <div style={{ fontSize: 11, color: 'var(--text-3)', marginTop: 2 }}>
                        {t.message_count} msg · {t.agent || 'local'}
                      </div>
                    </div>
                    <button
                      type="button"
                      aria-label={`Apagar conversa ${t.title}`}
                      style={{ ...btn, minHeight: 24, padding: '0 6px', fontSize: 11, opacity: 0.7 }}
                      onClick={(e) => { e.stopPropagation(); deleteThreadMut.mutate(t.id) }}
                    >
                      ✕
                    </button>
                  </div>
                )
              })
            )}
          </div>
        </aside>
      )}

      {/* Área principal de Conversa */}
      <main style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', minHeight: 0 }}>
        {/* Barra de escopo e provedor */}
        <div
          style={{
            padding: '10px 18px',
            borderBottom: '1px solid var(--border-1)',
            background: 'var(--bg-1)',
            display: 'flex',
            flexWrap: 'wrap',
            gap: 8,
            alignItems: 'center',
            justifyContent: 'space-between',
          }}
        >
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
            {!sidebarOpen && (
              <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px' }} onClick={() => setSidebarOpen(true)}>
                ☰ Conversas
              </button>
            )}
            <span style={{ fontSize: 12, color: 'var(--text-3)', fontWeight: 600 }}>Escopo:</span>
            {SCOPE_KINDS.map((k) => {
              const on = (scopes.kinds ?? []).includes(k.id)
              return (
                <button
                  key={k.id}
                  type="button"
                  onClick={() => toggleKind(k.id)}
                  style={{
                    height: 26,
                    padding: '0 10px',
                    borderRadius: 999,
                    border: `1px solid ${on ? 'rgba(139,92,246,0.55)' : 'var(--border-1)'}`,
                    background: on ? 'rgba(139,92,246,0.16)' : 'var(--bg-2)',
                    color: on ? '#ddd6fe' : 'var(--text-2)',
                    fontSize: 11.5,
                    cursor: 'pointer',
                  }}
                >
                  {k.label}
                </button>
              )
            })}
            {(scopes.doc_ids?.length ?? 0) > 0 && (
              <button
                type="button"
                onClick={clearDocScope}
                style={{
                  height: 26,
                  padding: '0 10px',
                  borderRadius: 999,
                  border: '1px solid rgba(56,189,248,0.5)',
                  background: 'rgba(56,189,248,0.14)',
                  color: '#bae6fd',
                  fontSize: 11.5,
                  cursor: 'pointer',
                }}
              >
                @Órbita ({scopes.doc_ids!.length} doc) ✕
              </button>
            )}
          </div>

          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <label style={{ fontSize: 12, color: 'var(--text-3)', display: 'flex', alignItems: 'center', gap: 6 }}>
              Motor:
              <select
                aria-label="Agente da conversa"
                value={agent}
                onChange={(e) => changeAgent(e.target.value)}
                style={{ ...input, height: 28, padding: '0 8px', fontSize: 12, width: 'auto' }}
              >
                {AGENTS.map((a) => (
                  <option key={a.id} value={a.id}>{a.label}</option>
                ))}
              </select>
            </label>
            {liveTerminals.length > 0 && (
              <select
                aria-label="Terminal destino"
                value={targetTerm?.id ?? ''}
                onChange={(e) => setSelectedTerm(e.target.value)}
                style={{ ...input, height: 28, padding: '0 8px', fontSize: 12, width: 'auto', maxWidth: 180 }}
              >
                {liveTerminals.map((t) => (
                  <option key={t.id} value={t.id}>⌘ {termLabel(t)}</option>
                ))}
              </select>
            )}
          </div>
        </div>

        {/* Feed de mensagens */}
        <div style={{ flex: 1, overflowY: 'auto', padding: '18px 22px', display: 'flex', flexDirection: 'column', gap: 14 }}>
          {notice && (
            <div style={{ padding: '8px 12px', borderRadius: 8, background: 'rgba(16,185,129,0.12)', border: '1px solid rgba(16,185,129,0.3)', color: '#a7f3d0', fontSize: 12.5 }}>
              {notice}
            </div>
          )}

          {messages.length === 0 ? (
            <div style={{ margin: 'auto', maxWidth: 560, textAlign: 'center', padding: 24 }}>
              <div style={{ fontSize: 24, marginBottom: 8 }}>✦</div>
              <h2 style={{ margin: '0 0 8px', fontSize: 18, color: 'var(--text-1)' }}>Converse com o Second Brain</h2>
              <p style={{ ...muted, fontSize: 13.5, lineHeight: 1.5, margin: '0 0 18px' }}>
                Faça perguntas sobre decisões (ADRs), reuniões, specs ou regras ativas. Toda resposta cita os trechos verificados com links clicáveis — itens marcados como <strong>Só humano</strong> ou no <strong>Inbox</strong> nunca vazam para cá.
              </p>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, justifyContent: 'center' }}>
                {[
                  'Quais decisões de arquitetura estão ativas?',
                  'Quais regras os agentes precisam seguir?',
                  'O que foi decidido nas últimas reuniões?',
                ].map((s) => (
                  <button
                    key={s}
                    type="button"
                    style={{ ...btn, minHeight: 30, fontSize: 12 }}
                    onClick={() => { setDraft(s); sendMut.mutate(s) }}
                  >
                    {s}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            messages.map((m) => (
              <article
                key={m.id}
                style={{
                  alignSelf: m.role === 'user' ? 'flex-end' : 'stretch',
                  maxWidth: m.role === 'user' ? '76%' : '100%',
                  background: m.role === 'user' ? 'rgba(139,92,246,0.16)' : 'var(--bg-1)',
                  border: `1px solid ${m.role === 'user' ? 'rgba(139,92,246,0.38)' : 'var(--border-1)'}`,
                  borderRadius: 12,
                  padding: '12px 16px',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6, fontSize: 11.5, color: 'var(--text-3)' }}>
                  <strong style={{ color: m.role === 'user' ? '#ddd6fe' : 'var(--text-2)' }}>
                    {m.role === 'user' ? 'Você' : '✦ Second Brain'}
                  </strong>
                  <span>
                    {m.cost ? `${m.cost} · ` : ''}
                    {hhmm(m.created_at)}
                  </span>
                </div>

                <div style={{ whiteSpace: 'pre-wrap', fontSize: 13.5, lineHeight: 1.6, color: 'var(--text-1)' }}>
                  {m.role === 'assistant'
                    ? renderCitedText(m.content, m.citations ?? [], (bid, n) => {
                        const b = blocksMap[bid]
                        if (b) setCitedBlock({ n, block: b })
                      })
                    : m.content}
                </div>

                {m.role === 'assistant' && (
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 12, paddingTop: 10, borderTop: '1px solid var(--border-1)' }}>
                    {m.block_ids.length > 0 && (
                      <>
                        <button
                          type="button"
                          style={{ ...btn, minHeight: 28, fontSize: 12 }}
                          onClick={() => {
                            addToPack(m.block_ids)
                            openPackDrawer()
                          }}
                        >
                          📦 Pinar citados ({m.block_ids.length})
                        </button>
                        <button
                          type="button"
                          style={{ ...btn, minHeight: 28, fontSize: 12 }}
                          onClick={() => sendToTerminal(m)}
                        >
                          ⌘ Enviar fontes p/ Terminal
                        </button>
                      </>
                    )}
                    <button
                      type="button"
                      style={{ ...btn, minHeight: 28, fontSize: 12 }}
                      disabled={saveNoteMut.isPending}
                      onClick={() => saveNoteMut.mutate(m)}
                    >
                      ✎ Salvar como Nota
                    </button>
                  </div>
                )}
              </article>
            ))
          )}
          <div ref={messagesEndRef} />
        </div>

        {/* Composer */}
        <div style={{ padding: '12px 18px', borderTop: '1px solid var(--border-1)', background: 'var(--bg-1)' }}>
          {sendMut.isError && <ErrorLine error={sendMut.error} />}
          <div style={{ display: 'flex', gap: 10, alignItems: 'flex-end' }}>
            <textarea
              aria-label="Pergunta ao Second Brain"
              placeholder="Pergunte sobre ADRs, reuniões, specs ou regras… (Enter envia, Shift+Enter quebra linha)"
              rows={2}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  submit()
                }
              }}
              style={{ ...input, flex: 1, minHeight: 46, maxHeight: 140, resize: 'vertical', padding: '10px 12px', fontSize: 13.5 }}
            />
            <button
              type="button"
              style={{ ...btnPrimary, minHeight: 44, padding: '0 18px', fontSize: 13 }}
              disabled={draft.trim().length < 2 || sendMut.isPending}
              onClick={submit}
            >
              {sendMut.isPending ? 'Buscando…' : 'Enviar ↵'}
            </button>
          </div>
        </div>
      </main>

      {/* Citation Drawer à direita quando o usuário clica em [N] */}
      {citedBlock && (
        <aside
          aria-label="Fonte citada"
          style={{
            width: 340,
            flexShrink: 0,
            borderLeft: '1px solid var(--border-1)',
            background: 'var(--bg-1)',
            display: 'flex',
            flexDirection: 'column',
            minHeight: 0,
          }}
        >
          <div style={{ padding: '12px 14px', borderBottom: '1px solid var(--border-1)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <strong style={{ fontSize: 13 }}>Fonte [{citedBlock.n}]</strong>
            <button type="button" style={{ ...btn, minHeight: 26, padding: '0 8px' }} onClick={() => setCitedBlock(null)}>✕</button>
          </div>
          <div style={{ flex: 1, overflowY: 'auto', padding: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div>
              <div style={{ fontSize: 14, fontWeight: 600, color: 'var(--text-1)' }}>{citedBlock.block.doc_title}</div>
              {citedBlock.block.section_path && (
                <div style={{ fontSize: 12, color: 'var(--text-3)', marginTop: 3 }}>Seção: {citedBlock.block.section_path}</div>
              )}
              <div style={{ fontSize: 11.5, color: 'var(--text-3)', marginTop: 3 }}>
                Bloco #{citedBlock.block.id} · {DOC_KIND_META[citedBlock.block.doc_status]?.label ?? citedBlock.block.doc_status}
              </div>
            </div>
            <div
              style={{
                padding: 12,
                borderRadius: 8,
                background: 'var(--bg-2)',
                border: '1px solid var(--border-1)',
                fontSize: 13,
                lineHeight: 1.55,
                whiteSpace: 'pre-wrap',
                color: 'var(--text-1)',
              }}
            >
              {citedBlock.block.text}
            </div>
            <button
              type="button"
              style={{ ...btnPrimary, minHeight: 32, fontSize: 12.5 }}
              onClick={() => {
                addToPack([citedBlock.block.id])
                openPackDrawer()
              }}
            >
              📦 Adicionar este bloco ao Pacote
            </button>
          </div>
        </aside>
      )}
    </div>
  )
}
