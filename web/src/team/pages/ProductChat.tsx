import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { teamApi } from '../api'
import { triagesKey, useMarkTriageSeen, useMembers, useProjects, useTriages } from '../queries'
import type { Card, CardTriage, ChatDraft, ChatMessage, ChatResponse } from '../types'
import { btn, btnPrimary } from '../ui'

const panel = {
  background: 'var(--surface)',
  border: '1px solid var(--border)',
  borderRadius: 10,
  padding: 16,
} as const

const input = {
  width: '100%',
  padding: '8px 10px',
  borderRadius: 8,
  border: '1px solid var(--border)',
  background: 'var(--bg)',
  color: 'var(--text)',
  font: 'inherit',
  boxSizing: 'border-box' as const,
} as const

const label = {
  display: 'block',
  fontSize: 12,
  color: 'var(--text-2)',
  marginBottom: 4,
} as const

function statusLabel(s: CardTriage['status']) {
  switch (s) {
    case 'pending': return 'Aguardando Cockpit do eng…'
    case 'summarizing': return 'Agente do eng analisando o repositório…'
    case 'done': return 'Resumo pronto'
    case 'error': return 'Erro ao resumir'
  }
}

export function ProductChat() {
  const qc = useQueryClient()
  const projects = useProjects()
  const members = useMembers()
  const triages = useTriages()
  const markSeen = useMarkTriageSeen()

  const [messages, setMessages] = useState<ChatMessage[]>([
    { role: 'assistant', content: 'Oi! Me conte o que você quer pedir para engenharia. Eu ajudo a refinar e monto o card pronto para enviar ao engenheiro.' },
  ])
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [chatErr, setChatErr] = useState('')
  const [agentUsed, setAgentUsed] = useState('')

  // Campos do rascunho de card
  const [title, setTitle] = useState('')
  const [goal, setGoal] = useState('')
  const [type, setType] = useState<'historia' | 'bug' | 'tarefa'>('historia')
  const [criteriaText, setCriteriaText] = useState('')
  const [projectId, setProjectId] = useState<string>('')
  const [assigneeId, setAssigneeId] = useState<string>('')
  const [dispatching, setDispatching] = useState(false)
  const [dispatchErr, setDispatchErr] = useState('')
  const [dispatchOk, setDispatchOk] = useState('')

  useEffect(() => {
    if (!projectId && projects.data && projects.data.length > 0) {
      setProjectId(String(projects.data[0].id))
    }
  }, [projectId, projects.data])

  useEffect(() => {
    if (!assigneeId && members.data && members.data.length > 0) {
      setAssigneeId(String(members.data[0].id))
    }
  }, [assigneeId, members.data])

  function applyDraft(d: ChatDraft) {
    setTitle(d.title || '')
    setGoal(d.goal || '')
    setType(d.type || 'historia')
    const crit = d.criteria && d.criteria.length > 0 ? d.criteria : (d.done_when ? [d.done_when] : [])
    setCriteriaText(crit.join('\n'))
  }

  async function sendMessage(e: React.FormEvent) {
    e.preventDefault()
    const trimmed = text.trim()
    if (!trimmed || sending) return
    const next: ChatMessage[] = [...messages, { role: 'user', content: trimmed }]
    setMessages(next)
    setText('')
    setChatErr('')
    setSending(true)
    try {
      const res = await teamApi<ChatResponse>('/api/chat', {
        method: 'POST',
        body: { messages: next },
      })
      setMessages([...next, { role: 'assistant', content: res.reply }])
      if (res.agent) setAgentUsed(res.agent)
      if (res.draft) applyDraft(res.draft)
    } catch (err) {
      setChatErr(err instanceof Error ? err.message : 'erro ao falar com o assistente')
    } finally {
      setSending(false)
    }
  }

  async function dispatchCard(e: React.FormEvent) {
    e.preventDefault()
    if (!title.trim() || !assigneeId || dispatching) return
    setDispatchErr('')
    setDispatchOk('')
    setDispatching(true)
    try {
      const criteria = criteriaText.split('\n').map((s) => s.trim()).filter(Boolean)
      const res = await teamApi<{ card: Card; triage: CardTriage }>('/api/chat/dispatch', {
        method: 'POST',
        body: {
          project_id: projectId ? Number(projectId) : null,
          assignee_id: Number(assigneeId),
          title: title.trim(),
          goal: goal.trim(),
          type,
          criteria,
        },
      })
      setDispatchOk(`Card ${res.card.key} criado e enviado para ${res.triage.assignee_name}. O agente local vai gerar o resumo técnico.`)
      setTitle('')
      setGoal('')
      setCriteriaText('')
      await Promise.all([
        qc.invalidateQueries({ queryKey: triagesKey }),
        qc.invalidateQueries({ queryKey: ['backlog'] }),
        qc.invalidateQueries({ queryKey: ['cards'] }),
      ])
    } catch (err) {
      setDispatchErr(err instanceof Error ? err.message : 'não foi possível enviar o card')
    } finally {
      setDispatching(false)
    }
  }

  const triageList = triages.data ?? []

  return (
    <div style={{ maxWidth: 1120, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 16 }}>
      <header style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', flexWrap: 'wrap', gap: 8 }}>
        <div>
          <h1 style={{ margin: 0, fontSize: 22 }}>Assistente de Produto</h1>
          <p style={{ margin: '4px 0 0', fontSize: 13, color: 'var(--text-2)' }}>
            Converse para refinar um pedido, envie o card para um engenheiro e receba o resumo técnico do agente local.
          </p>
        </div>
        {agentUsed && <span style={{ fontSize: 12, color: 'var(--text-2)' }}>CLI ativo: <code>{agentUsed}</code></span>}
      </header>

      <div style={{ display: 'grid', gridTemplateColumns: 'minmax(0, 1.2fr) minmax(0, 1fr)', gap: 16, alignItems: 'start' }}>
        {/* Coluna do chat */}
        <section style={{ ...panel, display: 'flex', flexDirection: 'column', gap: 12, minHeight: 460 }}>
          <div style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 10, maxHeight: 440, overflowY: 'auto', paddingRight: 4 }}>
            {messages.map((m, idx) => (
              <div
                key={idx}
                style={{
                  alignSelf: m.role === 'user' ? 'flex-end' : 'flex-start',
                  maxWidth: '88%',
                  padding: '10px 12px',
                  borderRadius: 10,
                  background: m.role === 'user' ? 'var(--accent)' : 'var(--bg)',
                  color: m.role === 'user' ? '#0e1014' : 'var(--text)',
                  border: m.role === 'user' ? 'none' : '1px solid var(--border)',
                  whiteSpace: 'pre-wrap',
                  fontSize: 14,
                  lineHeight: 1.45,
                }}
              >
                {m.content}
              </div>
            ))}
            {sending && (
              <div style={{ fontSize: 13, color: 'var(--text-2)', fontStyle: 'italic' }}>
                Assistente pensando…
              </div>
            )}
          </div>

          {chatErr && <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>{chatErr}</p>}

          <form onSubmit={sendMessage} style={{ display: 'flex', gap: 8 }}>
            <input
              aria-label="Mensagem para o assistente"
              placeholder="Ex.: Precisamos de um botão para exportar relatórios em CSV…"
              value={text}
              onChange={(e) => setText(e.target.value)}
              disabled={sending}
              style={{ ...input, flex: 1 }}
            />
            <button type="submit" disabled={sending || !text.trim()} style={btnPrimary}>
              {sending ? 'Enviando…' : 'Enviar'}
            </button>
          </form>
        </section>

        {/* Coluna do card + retorno dos agentes */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <form onSubmit={dispatchCard} style={{ ...panel, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <strong style={{ fontSize: 15 }}>Card para enviar ao engenheiro</strong>

            <div>
              <label style={label} htmlFor="chat-title">Título</label>
              <input id="chat-title" value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Preenchido pelo chat ou digite aqui" style={input} />
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 8 }}>
              <div>
                <label style={label} htmlFor="chat-type">Tipo</label>
                <select id="chat-type" value={type} onChange={(e) => setType(e.target.value as 'historia' | 'bug' | 'tarefa')} style={input}>
                  <option value="historia">História</option>
                  <option value="tarefa">Tarefa</option>
                  <option value="bug">Bug</option>
                </select>
              </div>
              <div>
                <label style={label} htmlFor="chat-proj">Projeto</label>
                <select id="chat-proj" value={projectId} onChange={(e) => setProjectId(e.target.value)} style={input}>
                  <option value="">Sem projeto</option>
                  {(projects.data ?? []).map((p) => (
                    <option key={p.id} value={p.id}>{p.name}</option>
                  ))}
                </select>
              </div>
              <div>
                <label style={label} htmlFor="chat-eng">Engenheiro</label>
                <select id="chat-eng" value={assigneeId} onChange={(e) => setAssigneeId(e.target.value)} style={input}>
                  {(members.data ?? []).map((m) => (
                    <option key={m.id} value={m.id}>{m.name}</option>
                  ))}
                </select>
              </div>
            </div>

            <div>
              <label style={label} htmlFor="chat-goal">Objetivo</label>
              <textarea id="chat-goal" rows={2} value={goal} onChange={(e) => setGoal(e.target.value)} style={input} />
            </div>

            <div>
              <label style={label} htmlFor="chat-criteria">Critérios de aceite (um por linha)</label>
              <textarea id="chat-criteria" rows={3} value={criteriaText} onChange={(e) => setCriteriaText(e.target.value)} style={input} />
            </div>

            {dispatchErr && <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>{dispatchErr}</p>}
            {dispatchOk && <p role="status" style={{ margin: 0, color: 'var(--ok)', fontSize: 13 }}>{dispatchOk}</p>}

            <button type="submit" disabled={dispatching || !title.trim() || !assigneeId} style={btnPrimary}>
              {dispatching ? 'Criando…' : 'Criar e notificar eng'}
            </button>
          </form>

          <section style={{ ...panel, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <strong style={{ fontSize: 15 }}>Retornos dos agentes ({triageList.length})</strong>
            {triageList.length === 0 ? (
              <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>
                Nenhum card enviado ainda. Quando você enviar um card, o agente do engenheiro analisa o repositório e devolve o resumo aqui.
              </p>
            ) : (
              triageList.map((t) => (
                <article
                  key={t.id}
                  style={{
                    padding: 12,
                    borderRadius: 8,
                    border: t.status === 'done' && !t.seen_by_product_at ? '1px solid var(--ok)' : '1px solid var(--border)',
                    background: 'var(--bg)',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <Link to={`/historia/${t.card_key}`} style={{ fontWeight: 600, color: 'var(--text)' }}>
                      {t.card_key} · {t.card_title}
                    </Link>
                    <span style={{ fontSize: 12, color: t.status === 'done' ? 'var(--ok)' : t.status === 'error' ? 'var(--err)' : 'var(--text-2)' }}>
                      {statusLabel(t.status)}
                    </span>
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--text-2)' }}>
                    Eng: {t.assignee_name}{t.project_name ? ` · ${t.project_name}` : ''}
                  </div>
                  {t.summary && (
                    <div style={{ whiteSpace: 'pre-wrap', fontSize: 13, lineHeight: 1.45, marginTop: 4 }}>
                      {t.summary}
                    </div>
                  )}
                  {t.error && (
                    <div style={{ fontSize: 13, color: 'var(--err)' }}>{t.error}</div>
                  )}
                  {(t.status === 'done' || t.status === 'error') && !t.seen_by_product_at && (
                    <div>
                      <button type="button" style={btn} onClick={() => markSeen.mutate(t.id)}>
                        Marcar como visto
                      </button>
                    </div>
                  )}
                </article>
              ))
            )}
          </section>
        </div>
      </div>
    </div>
  )
}
