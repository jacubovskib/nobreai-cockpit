import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { teamApi } from '../api'
import { IconAssistant, IconCheck, IconSend } from '../icons'
import { triagesKey, useMarkTriageSeen, useMembers, useProjects, useTriages } from '../queries'
import type { Card, CardTriage, ChatDraft, ChatMessage, ChatResponse } from '../types'
import { Badge, Button, EmptyState, Panel, Tabs, type Tone } from '../ui'
import '../styles/assistant.css'

const STATUS_TONE: Record<CardTriage['status'], Tone> = { pending: 'neutral', summarizing: 'brand', done: 'ok', error: 'err' }

// Começos de conversa: só preenchem o campo, quem envia é a pessoa.
const SUGESTOES = [
  { rotulo: 'Nova funcionalidade', texto: 'Quero pedir uma nova funcionalidade: ' },
  { rotulo: 'Relatar um bug', texto: 'Encontrei um problema que precisa de correção: ' },
  { rotulo: 'Melhorar algo que já existe', texto: 'Quero melhorar algo que já existe no produto: ' },
]

// Retorno que ainda pede atenção do produto: terminou (pronto ou erro) e não foi visto. Mesma conta do sino.
const naoVisto = (t: CardTriage) => (t.status === 'done' || t.status === 'error') && !t.seen_by_product_at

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
  const [tab, setTab] = useState('rascunho')
  const inputRef = useRef<HTMLInputElement>(null)
  const logRef = useRef<HTMLDivElement>(null)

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

  // A conversa acompanha a última mensagem.
  useEffect(() => {
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [messages, sending])

  function applyDraft(d: ChatDraft) {
    setTitle(d.title || '')
    setGoal(d.goal || '')
    setType(d.type || 'historia')
    const crit = d.criteria && d.criteria.length > 0 ? d.criteria : (d.done_when ? [d.done_when] : [])
    setCriteriaText(crit.join('\n'))
    // O rascunho novo precisa estar à vista, mesmo se a pessoa estava nos retornos.
    setTab('rascunho')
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
  const pendentes = triageList.filter(naoVisto).length
  const conversaVazia = !messages.some((m) => m.role === 'user')

  function usarSugestao(texto: string) {
    setText(texto)
    inputRef.current?.focus()
  }

  const rascunho = (
    <form onSubmit={dispatchCard} className="team-assist-form">
      <div>
        <h2 className="team-section-title">Card para enviar ao engenheiro</h2>
        <p className="team-assist-hint">O assistente preenche pelos dados da conversa; ajuste o que quiser antes de enviar.</p>
      </div>

      <div>
        <label className="team-field-label" htmlFor="chat-title">Título</label>
        <input id="chat-title" className="team-input" value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Preenchido pelo chat ou digite aqui" />
      </div>

      <div className="team-assist-form-grid">
        <div>
          <label className="team-field-label" htmlFor="chat-type">Tipo</label>
          <select id="chat-type" className="team-input" value={type} onChange={(e) => setType(e.target.value as 'historia' | 'bug' | 'tarefa')}>
            <option value="historia">História</option>
            <option value="tarefa">Tarefa</option>
            <option value="bug">Bug</option>
          </select>
        </div>
        <div>
          <label className="team-field-label" htmlFor="chat-proj">Projeto</label>
          <select id="chat-proj" className="team-input" value={projectId} onChange={(e) => setProjectId(e.target.value)}>
            <option value="">Sem projeto</option>
            {(projects.data ?? []).map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
        </div>
        <div>
          <label className="team-field-label" htmlFor="chat-eng">Engenheiro</label>
          <select id="chat-eng" className="team-input" value={assigneeId} onChange={(e) => setAssigneeId(e.target.value)}>
            {(members.data ?? []).map((m) => (
              <option key={m.id} value={m.id}>{m.name}</option>
            ))}
          </select>
        </div>
      </div>

      <div>
        <label className="team-field-label" htmlFor="chat-goal">Objetivo</label>
        <textarea id="chat-goal" className="team-input" rows={2} value={goal} onChange={(e) => setGoal(e.target.value)} />
      </div>

      <div>
        <label className="team-field-label" htmlFor="chat-criteria">Critérios de aceite (um por linha)</label>
        <textarea id="chat-criteria" className="team-input" rows={3} value={criteriaText} onChange={(e) => setCriteriaText(e.target.value)} />
      </div>

      {dispatchErr && <p role="alert" className="team-assist-error">{dispatchErr}</p>}
      {dispatchOk && <p role="status" className="team-assist-ok">{dispatchOk}</p>}

      <Button type="submit" variant="primary" icon={<IconSend size={14} />} disabled={dispatching || !title.trim() || !assigneeId}>
        {dispatching ? 'Criando…' : 'Criar e notificar eng'}
      </Button>
    </form>
  )

  const retornos = triageList.length === 0 ? (
    <EmptyState icon={<IconAssistant size={18} />} title="Sem retornos por enquanto">
      Nenhum card enviado ainda. Quando você enviar um card, o agente do engenheiro analisa o repositório e devolve o resumo aqui.
    </EmptyState>
  ) : (
    <div className="team-assist-triages">
      {triageList.map((t) => (
        <article key={t.id} className={`team-assist-triage${t.status === 'done' && !t.seen_by_product_at ? ' team-assist-triage-unread' : ''}`}>
          <div className="team-assist-triage-head">
            <Link to={`/historia/${t.card_key}`} className="team-assist-triage-link">
              {t.card_key} · {t.card_title}
            </Link>
            <Badge tone={STATUS_TONE[t.status]}>{statusLabel(t.status)}</Badge>
          </div>
          <div className="team-assist-triage-meta">
            Eng: {t.assignee_name}{t.project_name ? ` · ${t.project_name}` : ''}
          </div>
          {t.summary && <div className="team-assist-triage-summary">{t.summary}</div>}
          {t.error && <div className="team-assist-error">{t.error}</div>}
          {naoVisto(t) && (
            <div>
              <Button size="sm" icon={<IconCheck size={13} />} onClick={() => markSeen.mutate(t.id)}>
                Marcar como visto
              </Button>
            </div>
          )}
        </article>
      ))}
    </div>
  )

  return (
    <div className="team-page">
      <header className="team-page-head">
        <div>
          <h1 className="team-page-title">Assistente de Produto</h1>
          <p className="team-page-sub">
            Converse para refinar um pedido, envie o card para um engenheiro e receba o resumo técnico do agente local.
          </p>
        </div>
      </header>

      <div className="team-assist-layout">
        <section className="team-card team-assist-chat" aria-label="Conversa com o assistente">
          <div className="team-assist-chat-head">
            <div className="team-row">
              <span className="team-assist-mark"><IconAssistant size={15} /></span>
              <h2 className="team-section-title">Conversa</h2>
            </div>
            {agentUsed && <span className="team-assist-cli">CLI ativo: <code>{agentUsed}</code></span>}
          </div>

          <div ref={logRef} className="team-assist-messages" role="log" aria-label="Mensagens">
            {messages.map((m, idx) => (
              <div key={idx} className={`team-assist-msg team-assist-msg-${m.role}`}>{m.content}</div>
            ))}
            {sending && <p className="team-assist-thinking">Assistente pensando…</p>}
          </div>

          {conversaVazia && (
            <div className="team-assist-suggestions" role="group" aria-label="Sugestões para começar">
              {SUGESTOES.map((s) => (
                <Button key={s.rotulo} size="xs" className="team-assist-chip" onClick={() => usarSugestao(s.texto)}>{s.rotulo}</Button>
              ))}
            </div>
          )}

          {chatErr && <p role="alert" className="team-assist-error">{chatErr}</p>}

          <form onSubmit={sendMessage} className="team-assist-composer">
            <input
              ref={inputRef}
              className="team-input"
              aria-label="Mensagem para o assistente"
              placeholder="Ex.: Precisamos de um botão para exportar relatórios em CSV…"
              autoComplete="off"
              value={text}
              onChange={(e) => setText(e.target.value)}
              disabled={sending}
            />
            <Button type="submit" variant="primary" disabled={sending || !text.trim()}>
              {sending ? 'Enviando…' : 'Enviar'}
            </Button>
          </form>
        </section>

        <Panel>
          <Tabs
            label="Rascunho e retorno dos agentes"
            value={tab}
            onChange={setTab}
            tabs={[
              { id: 'rascunho', label: 'Rascunho', content: rascunho },
              {
                id: 'retorno',
                label: (
                  <>
                    Retorno dos agentes
                    {pendentes > 0 && <Badge tone="ok" aria-label={`${pendentes} ${pendentes === 1 ? 'não visto' : 'não vistos'}`}>{pendentes}</Badge>}
                  </>
                ),
                content: retornos,
              },
            ]}
          />
        </Panel>
      </div>
    </div>
  )
}
