import { useState } from 'react'
import { Link, Navigate, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi, teamFetch } from '../api'
import { PasteMarkdown, type Parsed } from '../PasteMarkdown'
import { cardDetailQuery, sprintBoardKey, storyKey, useMe, useMembers, useSprintBoard } from '../queries'
import { COLUMNS, LIMITS, type BacklogView, type Card, type CardDetail, type CardType, type DevSession, type Member, type Me, type Priority, type Question } from '../types'
import {
  ClassFields, CUSTO_RESTRITO, ErrorLine, PRIORITY_LABEL, SOON_2B, SyncNotice, TYPE_ICON, TYPE_LABEL, VEM_DO_DEV, btn, btnPrimary,
  doDispositivo, draftOf, duration, input, label, panel, parsePoints, pode, splitLabels, usd, useEpics, when,
} from '../ui'

type Names = Record<string, Member>

// Quem edita título, objetivo e classificação: o épico tem ação própria.
const podeEditar = (me: Me | undefined, card: Card) => pode(me, card.type === 'epico' ? 'editar_epico' : 'editar_backlog')
const nameOf = (names: Names, id: number | null | undefined) => (id == null ? 'alguém' : names[String(id)]?.name ?? `membro ${id}`)

// Campo de produto editável: o PATCH leva só o campo que mudou.
function ProductField({ id, text, field, limit, multiline, cardKey, names, canEdit }: {
  id: 'title' | 'goal' | 'done_when'; text: string; field: Card['title']; limit: number; multiline: boolean
  cardKey: string; names: Names; canEdit: boolean
}) {
  const qc = useQueryClient()
  const [draft, setDraft] = useState(field.value)
  const [base, setBase] = useState(field.value) // último valor do servidor que o rascunho conhece
  const [error, setError] = useState('')
  // Valor novo do servidor: sem edição local (ou igual ao rascunho) acompanha; com edição, mantém o rascunho.
  if (field.value !== base && (draft === base || draft === field.value)) {
    setDraft(field.value)
    setBase(field.value)
  }
  const stale = field.value !== base
  const save = useMutation({
    mutationFn: () => teamApi(`/api/cards/${cardKey}`, { method: 'PATCH', body: { [id]: draft } }),
    onSuccess: () => { setError(''); qc.invalidateQueries({ queryKey: ['card', cardKey] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e) => setError(errText(e)),
  })
  const Tag = multiline ? 'textarea' : 'input'
  const dirty = draft !== field.value
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <label style={label} htmlFor={`f-${id}`}>{text}</label>
      <Tag id={`f-${id}`} style={{ ...input, minHeight: multiline ? 90 : undefined }} value={draft} maxLength={limit} readOnly={!canEdit}
        onChange={(e) => setDraft(e.target.value)} />
      <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
        {canEdit && (
          <button type="button" style={btn} disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
            Salvar {text.toLowerCase()}
          </button>
        )}
        <span style={{ fontSize: 12, color: 'var(--text-2)' }}>
          editado por {nameOf(names, field.updated_by)} ({field.origin}) em {when(field.updated_at)}
        </span>
      </div>
      {stale && <p role="status" style={{ margin: 0, color: 'var(--warn)', fontSize: 13 }}>Este campo mudou no servidor; salve para sobrescrever ou recarregue.</p>}
      <ErrorLine text={error} />
    </div>
  )
}

function Assignee({ card, names, canEdit }: { card: Card; names: Names; canEdit: boolean }) {
  const qc = useQueryClient()
  const members = useMembers()
  const [error, setError] = useState('')
  const change = useMutation({
    mutationFn: (id: number | null) => teamApi(`/api/cards/${card.key}`, { method: 'PATCH', body: { assignee_id: id } }),
    onSuccess: () => { setError(''); qc.invalidateQueries({ queryKey: ['card', card.key] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e) => setError(errText(e)),
  })
  const list = [...(members.data ?? [])]
  // Responsável removido continua aparecendo.
  if (card.assignee_id != null && !list.some((m) => m.id === card.assignee_id)) {
    list.push({ id: card.assignee_id, name: nameOf(names, card.assignee_id) } as Member)
  }
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <label style={label} htmlFor="f-resp">Responsável</label>
      <select id="f-resp" style={input} value={card.assignee_id ?? ''} disabled={card.synced || !canEdit}
        aria-describedby={card.synced ? 'f-resp-aviso' : undefined}
        onChange={(e) => change.mutate(e.target.value === '' ? null : Number(e.target.value))}>
        <option value="">sem responsável</option>
        {list.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
      </select>
      {card.synced && <span id="f-resp-aviso" style={{ fontSize: 12, color: 'var(--text-2)' }}>{SOON_2B}</span>}
      <ErrorLine text={error} />
    </div>
  )
}

// Tipo, prioridade, pontos, labels e épico (NAC-88). Card do dispositivo é só leitura.
function Classification({ card, me }: { card: Card; me: Me | undefined }) {
  const qc = useQueryClient()
  const doDev = doDispositivo(card)
  const epics = useEpics(card.project_id, card.key)
  const base = draftOf(card)
  const [draft, setDraft] = useState(base)
  const [error, setError] = useState('')
  const canEdit = podeEditar(me, card)
  const canEstimate = pode(me, 'estimar')
  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, unknown> = {}
      if (draft.type !== base.type) body.type = draft.type
      if (draft.priority !== base.priority) body.priority = draft.priority
      if (draft.points.trim() !== base.points) {
        const n = parsePoints(draft.points)
        if (n !== null && (!Number.isFinite(n) || n < 0)) throw new Error('pontos precisa ser um número maior ou igual a zero')
        body.points = n
      }
      if (splitLabels(draft.labels).join(' ') !== splitLabels(base.labels).join(' ')) body.labels = splitLabels(draft.labels)
      if (draft.type !== 'epico' && draft.epic !== base.epic) body.parent_id = draft.epic === '' ? null : Number(draft.epic)
      return teamApi(`/api/cards/${card.key}`, { method: 'PATCH', body })
    },
    onSuccess: () => { setError(''); qc.invalidateQueries({ queryKey: ['card', card.key] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e) => setError(errText(e)),
  })
  return (
    <section style={panel} aria-label="Classificação">
      <h2 style={{ fontSize: 15 }}>Classificação</h2>
      {doDev ? (
        <>
          <dl style={{ margin: 0, display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '4px 12px', fontSize: 13.5 }}>
            <dt style={label}>Tipo</dt><dd style={{ margin: 0 }}>{TYPE_ICON[card.type]} {TYPE_LABEL[card.type]}</dd>
            <dt style={label}>Prioridade</dt><dd style={{ margin: 0 }}>{PRIORITY_LABEL[card.priority]}</dd>
            <dt style={label}>Pontos</dt><dd style={{ margin: 0 }}>{card.points == null ? 'sem pontos' : card.points.toLocaleString('pt-BR')}</dd>
            <dt style={label}>Labels</dt><dd style={{ margin: 0 }}>{(card.labels ?? []).join(', ') || 'sem labels'}</dd>
            <dt style={label}>Épico</dt>
            <dd style={{ margin: 0 }}>{card.parent_key ? <Link to={`/card/${card.parent_key}`}>{card.parent_key}</Link> : 'sem épico'}</dd>
          </dl>
          <span style={{ fontSize: 12, color: 'var(--text-2)' }}>{VEM_DO_DEV}</span>
        </>
      ) : (
        <>
          <ClassFields draft={draft} onChange={setDraft} epics={epics}
            show={{ type: canEdit, priority: canEdit, labels: canEdit, epic: canEdit, points: canEstimate }} />
          {card.parent_key && <span style={{ fontSize: 12 }}>Épico atual: <Link to={`/card/${card.parent_key}`}>{card.parent_key}</Link></span>}
          <ErrorLine text={error} />
          {(canEdit || canEstimate) && (
            <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={save.isPending}
              onClick={() => { setError(''); save.mutate() }}>Salvar classificação</button>
          )}
        </>
      )}
      {card.type === 'epico' && (
        <div>
          <h3 style={{ fontSize: 13.5, margin: '0 0 6px' }}>Filhas</h3>
          {(card.children ?? []).length === 0 ? <span style={{ fontSize: 13, color: 'var(--text-2)' }}>sem filhas</span> : (
            <ul style={{ margin: 0, paddingLeft: 18, fontSize: 13.5 }}>
              {(card.children ?? []).map((ch) => (
                <li key={ch.key}>
                  <Link to={`/card/${ch.key}`}>{ch.key}</Link> {ch.title} · {COLUMNS.find((c) => c.id === ch.column)?.label ?? ch.column}
                  {ch.points != null && <> · {ch.points.toLocaleString('pt-BR')} pts</>}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </section>
  )
}

const noteStyle = { margin: 0, fontSize: 13, color: 'var(--text-2)' } as const

function DevGroup({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div>
      <strong style={{ fontSize: 13 }}>{title}</strong>
      <ul style={{ margin: '4px 0 0', paddingLeft: 18 }}>{children}</ul>
    </div>
  )
}

// Sessão: agente · modelo · início · duração, e tokens e custo só quando foram compartilhados.
function sessionLine(s: DevSession) {
  const tokens = s.input != null && s.output != null ? s.input + s.output + (s.cache_read ?? 0) + (s.cache_write ?? 0) : null
  const parts = [`${s.agent} · ${s.model}`, when(s.started_at), duration(s.duration_s)]
  if (s.cost_usd != null) {
    if (tokens != null) parts.push(`${tokens} tokens`)
    parts.push(usd(s.cost_usd))
  }
  return parts.join(' · ')
}

function DevSection({ card }: { card: Card }) {
  const d = card.dev
  const marks = [
    d.pause_reason && `Pausa: ${d.pause_reason}`,
    d.handoff_incomplete && 'Handoff incompleto',
    d.blocked_by && `Bloqueado por: ${d.blocked_by}`,
  ].filter(Boolean) as string[]
  const has = d.last_seen || d.where_stopped || d.how_to_test || d.branch || d.cost_usd != null || d.cost_restricted || marks.length
    || d.decisions.length || d.files.length || d.todos.length || d.sessions.length
  return (
    <section style={panel} aria-label="Do dev">
      <h2 style={{ fontSize: 15 }}>Do dev</h2>
      {!has && <p style={{ margin: 0, color: 'var(--text-2)' }}>ainda sem notícia do Cockpit do dev</p>}
      {card.sync_stopped_at && <p style={{ margin: 0, color: 'var(--warn)' }}>⚠ sem sincronização desde {when(card.sync_stopped_at)}</p>}
      {d.last_seen && <p style={{ margin: 0 }}>Última notícia: {when(d.last_seen)}</p>}
      {marks.length > 0 && (
        <p style={{ margin: 0, display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          {marks.map((m) => <span key={m} className="badge">{m}</span>)}
        </p>
      )}
      {d.where_stopped && <p style={{ margin: 0, whiteSpace: 'pre-wrap' }}>Onde parei: {d.where_stopped}</p>}
      {d.how_to_test && <p style={{ margin: 0, whiteSpace: 'pre-wrap' }}>Como testar: {d.how_to_test}</p>}
      {d.branch && <p style={{ margin: 0 }}>Branch: <span className="mono">{d.branch}</span></p>}
      {d.cost_restricted
        ? <p style={{ margin: 0 }}>Custo: {CUSTO_RESTRITO}</p>
        : d.cost_usd != null && <p style={{ margin: 0 }}>Custo: {usd(d.cost_usd)}</p>}
      {d.decisions.length > 0 && (
        <DevGroup title="Decisões">
          {d.decisions.map((x, i) => <li key={i} style={{ whiteSpace: 'pre-wrap' }}>{x.what} — {x.why}</li>)}
        </DevGroup>
      )}
      {d.files.length > 0 && (
        <DevGroup title="Arquivos essenciais">
          {d.files.map((f, i) => (
            <li key={i} style={{ whiteSpace: 'pre-wrap' }}>
              <span className="mono">{f.path}</span>{f.lines && ` (${f.lines})`} — {f.why}
            </li>
          ))}
        </DevGroup>
      )}
      {d.todos.length > 0 && (
        <DevGroup title="Pendências">
          {d.todos.map((t, i) => <li key={i} style={{ listStyle: 'none', marginLeft: -18 }}>{t.done ? '☑' : '☐'} {t.text}</li>)}
        </DevGroup>
      )}
      {d.sessions.length > 0 && (
        <DevGroup title="Sessões">
          {d.sessions.map((x, i) => <li key={i}>{sessionLine(x)}</li>)}
        </DevGroup>
      )}
    </section>
  )
}

function QuestionItem({ q, cardKey, names }: { q: Question; cardKey: string; names: Names }) {
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [answer, setAnswer] = useState('')
  // Erro no estado da mutação; Cancelar dá reset() e o formulário reabre limpo.
  // Com a resposta pendente, Cancelar fica desabilitado (sem segunda resposta por cima).
  const send = useMutation({
    mutationFn: () => teamApi(`/api/questions/${q.id}/answer`, { method: 'POST', body: { answer } }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['card', cardKey] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
  })
  const close = () => { send.reset(); setOpen(false) }
  const closed = q.answer !== ''
  return (
    <li style={{ display: 'flex', flexDirection: 'column', gap: 6, padding: 10, border: '1px solid var(--border)', borderRadius: 8, listStyle: 'none' }}>
      <span style={{ fontSize: 12, color: 'var(--text-2)' }}>
        {nameOf(names, q.author_id)} ({q.asked_by_side === 'dev' ? 'dev' : 'produto'}) para {q.addressed_to === 'dev' ? 'o dev' : 'produto'} em {when(q.created_at)}
      </span>
      <span style={{ whiteSpace: 'pre-wrap' }}>{q.text}</span>
      {closed ? (
        <span style={{ whiteSpace: 'pre-wrap', borderLeft: '3px solid var(--ok)', paddingLeft: 10 }}>
          {q.answer}
          <span style={{ display: 'block', fontSize: 12, color: 'var(--text-2)' }}>
            {nameOf(names, q.answered_by)} em {q.answered_at ? when(q.answered_at) : ''}
          </span>
        </span>
      ) : q.from_device ? (
        <span style={noteStyle}>{SOON_2B}</span>
      ) : open ? (
        <>
          <label style={label} htmlFor={`a-${q.id}`}>Resposta</label>
          <textarea id={`a-${q.id}`} style={{ ...input, minHeight: 70 }} maxLength={LIMITS.question} value={answer} onChange={(e) => setAnswer(e.target.value)} />
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={send.isPending || answer.trim() === ''}
              onClick={() => send.mutate(undefined, { onSuccess: () => { close(); setAnswer('') } })}>Enviar resposta</button>
            <button type="button" style={btn} disabled={send.isPending} onClick={close}>Cancelar</button>
          </div>
          <ErrorLine text={send.isError ? errText(send.error) : ''} />
        </>
      ) : (
        <button type="button" style={{ ...btn, alignSelf: 'flex-start' }} onClick={() => setOpen(true)}>Responder</button>
      )}
    </li>
  )
}

function Questions({ detail }: { detail: CardDetail }) {
  const qc = useQueryClient()
  const key = detail.card.key
  const names = detail.members_by_id
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const ask = useMutation({
    mutationFn: () => teamApi(`/api/cards/${key}/questions`, { method: 'POST', body: { text, addressed_to: 'dev' } }),
    onSuccess: () => { setText(''); setError(''); qc.invalidateQueries({ queryKey: ['card', key] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e) => setError(errText(e)),
  })
  return (
    <section style={panel} aria-label="Perguntas">
      <h2 style={{ fontSize: 15 }}>Perguntas</h2>
      {detail.questions.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhuma pergunta ainda.</p>}
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        {detail.questions.map((q) => <QuestionItem key={q.id} q={q} cardKey={key} names={names} />)}
      </ul>
      <label style={label} htmlFor="nova-pergunta">Nova pergunta</label>
      <textarea id="nova-pergunta" style={{ ...input, minHeight: 70 }} maxLength={LIMITS.question} value={text} onChange={(e) => setText(e.target.value)} />
      <ErrorLine text={error} />
      <button type="button" style={{ ...btn, alignSelf: 'flex-start' }} disabled={ask.isPending || text.trim() === ''} onClick={() => ask.mutate()}>
        Perguntar ao dev
      </button>
    </section>
  )
}

function ReviewActions({ card, me }: { card: Card; me: Me | undefined }) {
  const qc = useQueryClient()
  const [returning, setReturning] = useState(false)
  const [approving, setApproving] = useState(false)
  const [reason, setReason] = useState('')
  const [error, setError] = useState('') // só a validação local do motivo
  const refresh = () => { qc.invalidateQueries({ queryKey: ['card', card.key] }); qc.invalidateQueries({ queryKey: ['cards'] }) }
  const approve = useMutation({ mutationFn: () => teamApi(`/api/cards/${card.key}/approve`, { method: 'POST' }), onSuccess: refresh })
  const giveBack = useMutation({
    mutationFn: () => teamApi(`/api/cards/${card.key}/return`, { method: 'POST', body: { question: reason } }),
    onSuccess: refresh,
  })
  // Erro do servidor vem das mutações; abrir ou fechar uma ação dá reset() nelas.
  // Com um pedido pendente, nada troca nem fecha (busy).
  const busy = approve.isPending || giveBack.isPending
  const show = (a: boolean, r: boolean) => { approve.reset(); giveBack.reset(); setError(''); setApproving(a); setReturning(r) }
  const done = () => { show(false, false); setReason('') }
  function submitReturn() {
    if (reason.trim() === '') { setError('explique por que está devolvendo'); return }
    setError('')
    giveBack.mutate(undefined, { onSuccess: done })
  }
  const serverError = approve.isError ? errText(approve.error) : giveBack.isError ? errText(giveBack.error) : ''
  // A coluna do épico da web segue as filhas: o servidor recusa devolver (P3).
  const epicoDaWeb = card.type === 'epico' && !doDispositivo(card)
  return (
    <section style={panel} aria-label="Revisão">
      <h2 style={{ fontSize: 15 }}>Revisão</h2>
      <div style={{ display: 'flex', gap: 8 }}>
        {!approving && pode(me, 'aceitar') && <button type="button" style={btnPrimary} disabled={busy} onClick={() => show(true, false)}>Aprovar</button>}
        {!returning && !approving && !epicoDaWeb && !card.is_item && pode(me, 'devolver') && <button type="button" style={btn} disabled={busy} onClick={() => show(false, true)}>Devolver</button>}
      </div>
      {approving && (
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
          <span>Aprovar e mover para Concluído?</span>
          <button type="button" style={btnPrimary} disabled={approve.isPending} onClick={() => approve.mutate(undefined, { onSuccess: done })}>Confirmar</button>
          <button type="button" style={btn} disabled={busy} onClick={() => show(false, false)}>Cancelar</button>
        </div>
      )}
      {returning && (
        <>
          <label style={label} htmlFor="motivo">Motivo</label>
          <textarea id="motivo" style={{ ...input, minHeight: 70 }} maxLength={LIMITS.question} value={reason} onChange={(e) => setReason(e.target.value)} />
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={giveBack.isPending} onClick={submitReturn}>Enviar devolução</button>
            <button type="button" style={btn} disabled={busy} onClick={() => show(false, false)}>Cancelar</button>
          </div>
        </>
      )}
      <ErrorLine text={error || serverError} />
    </section>
  )
}

function CopyMarkdown({ cardKey }: { cardKey: string }) {
  const [state, setState] = useState<'' | 'ok' | 'fail'>('')
  const [md, setMd] = useState('')
  const [error, setError] = useState('')
  async function copy() {
    setError('')
    setState('')
    let text: string
    try {
      const res = await teamFetch(`/api/cards/${encodeURIComponent(cardKey)}/markdown`)
      if (!res.ok) throw new Error('não foi possível carregar o markdown')
      text = await res.text()
    } catch (e) {
      setError(errText(e))
      return
    }
    setMd(text)
    try {
      await navigator.clipboard.writeText(text)
      setState('ok')
    } catch {
      // Sem clipboard (ou recusado): mostra o texto para copiar à mão.
      setState('fail')
    }
  }
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
      <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
        <button type="button" style={btn} onClick={copy}>Copiar como markdown</button>
        {state === 'ok' && <span role="status" style={{ color: 'var(--ok)' }}>Copiado</span>}
      </div>
      {state === 'fail' && (
        <>
          <p role="status" style={{ margin: 0, color: 'var(--warn)' }}>Não foi possível copiar. Selecione o texto abaixo e copie.</p>
          <textarea aria-label="Markdown do card" readOnly style={{ ...input, minHeight: 160, fontFamily: 'var(--mono)' }} value={md} />
        </>
      )}
      <ErrorLine text={error} />
    </div>
  )
}

type Fields = Pick<Parsed, 'title' | 'goal' | 'done_when'>

// Colar markdown no card: mostra uma prévia só com o que mudou; o PATCH leva só esses campos e só depois de confirmar.
function PasteOnCard({ card }: { card: Card }) {
  const itemKeys = ['title', 'goal', 'done_when'] as const
  const qc = useQueryClient()
  const [preview, setPreview] = useState<Partial<Fields> | null>(null)
  const cur = { title: card.title.value, goal: card.goal.value, done_when: card.done_when.value }
  const save = useMutation({
    mutationFn: (body: Partial<Fields>) => teamApi(`/api/cards/${card.key}`, { method: 'PATCH', body }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['card', card.key] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
  })
  // Erro da mutação; Descartar e nova prévia dão reset(). Salvando, Descartar e
  // a colagem ficam desabilitados.
  const discard = () => { save.reset(); setPreview(null) }
  function onParsed(p: Parsed) {
    // Campo vazio no markdown colado não apaga o do card.
    const diff: Partial<Fields> = {}
    for (const k of itemKeys) if (p[k] !== '' && p[k] !== cur[k]) diff[k] = p[k]
    save.reset()
    setPreview(diff)
  }
  const names: Record<keyof Fields, string> = { title: 'Título', goal: 'Objetivo', done_when: 'Pronto quando' }
  const keys = preview ? (Object.keys(preview) as (keyof Fields)[]) : []
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
      <PasteMarkdown onParsed={onParsed} disabled={save.isPending} />
      {preview && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 10, border: '1px solid var(--border)', borderRadius: 8 }}>
          {keys.length === 0 && <span style={{ color: 'var(--text-2)' }}>Nada mudou em relação ao card.</span>}
          {keys.map((k) => (
            <div key={k}>
              <strong style={{ fontSize: 13 }}>{names[k]}</strong>
              <div style={{ whiteSpace: 'pre-wrap' }}>{preview[k]}</div>
            </div>
          ))}
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={keys.length === 0 || save.isPending} onClick={() => save.mutate(preview, { onSuccess: discard })}>Salvar campos colados</button>
            <button type="button" style={btn} disabled={save.isPending} onClick={discard}>Descartar</button>
          </div>
          <ErrorLine text={save.isError ? errText(save.error) : ''} />
        </div>
      )}
    </div>
  )
}

const FIELD_LABEL: Record<string, string> = {
  title: 'Título', goal: 'Objetivo', done_when: 'Pronto quando', assignee_id: 'Responsável', column: 'coluna',
  type: 'Tipo', parent_id: 'Épico', priority: 'Prioridade', points: 'Pontos', labels: 'Labels',
}
// Nomes das colunas no histórico (sem o "/ Handoff" do board).
const COLUMN_NAME: Record<string, string> = { backlog: 'Backlog', em_andamento: 'Em andamento', pausado: 'Pausado', revisao: 'Revisão', concluido: 'Concluído' }
const clip = (s: string) => (s.length > 80 ? `${s.slice(0, 80)}…` : s)

function History({ detail }: { detail: CardDetail }) {
  const names = detail.members_by_id
  const val = (field: string, v: string) => {
    if (field === 'column') return COLUMN_NAME[v] ?? v
    if (field === 'type') return TYPE_LABEL[v as CardType] ?? v
    if (field === 'priority') return PRIORITY_LABEL[v as Priority] ?? v
    if (field === 'parent_id') return v === '' ? 'sem épico' : v
    if (field === 'points') return v === '' ? 'sem pontos' : Number(v).toLocaleString('pt-BR')
    if (field === 'labels') return v === '' ? 'sem labels' : clip(v.split(',').join(', '))
    if (field !== 'assignee_id') return clip(v)
    return v === '' ? 'sem responsável' : nameOf(names, Number(v))
  }
  return (
    <section style={panel} aria-label="Histórico">
      <h2 style={{ fontSize: 15 }}>Histórico</h2>
      {detail.changes.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Sem mudanças ainda.</p>}
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
        {[...detail.changes].reverse().map((c) => (
          <li key={c.id} style={{ listStyle: 'none', fontSize: 13 }}>
            <strong>{nameOf(names, c.member_id)}</strong>{' '}
            {c.field === 'canceled' ? <>cancelou o card em {when(c.at)} ({c.origin})</> : (
              <>
                mudou {FIELD_LABEL[c.field] ?? c.field} em {when(c.at)} ({c.origin}):
                {' '}<span style={{ color: 'var(--text-2)' }}>{val(c.field, c.old)} → {val(c.field, c.new)}</span>
              </>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

function Cancel({ card, me }: { card: Card; me: Me | undefined }) {
  const qc = useQueryClient()
  const [ask, setAsk] = useState(false)
  // Erro no estado da mutação; Voltar dá reset() e some com ele (desabilitado com o pedido pendente).
  const cancel = useMutation({
    mutationFn: () => teamApi(`/api/cards/${card.key}/cancel`, { method: 'POST' }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['card', card.key] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
  })
  const back = () => { cancel.reset(); setAsk(false) }
  if (card.canceled_at || !pode(me, 'cancelar')) return null
  return (
    <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
      {!ask ? (
        <>
          <button type="button" style={btn} disabled={card.synced} aria-describedby={card.synced ? 'cancel-aviso' : undefined} onClick={() => setAsk(true)}>Cancelar card</button>
          {card.synced && <span id="cancel-aviso" style={noteStyle}>{SOON_2B}</span>}
        </>
      ) : (
        <>
          <span>Cancelar este card?</span>
          <button type="button" style={btnPrimary} disabled={cancel.isPending} onClick={() => cancel.mutate(undefined, { onSuccess: back })}>Confirmar cancelamento</button>
          <button type="button" style={btn} disabled={cancel.isPending} onClick={back}>Voltar</button>
        </>
      )}
      <ErrorLine text={cancel.isError ? errText(cancel.error) : ''} />
    </div>
  )
}

// Card de implementação: a linha "Implementa TIME-n · título" leva à história.
function ImplementsLine({ storyKeyOf }: { storyKeyOf: string }) {
  const q = useQuery(cardDetailQuery(storyKeyOf))
  const title = q.data?.card.title.value
  return (
    <p style={{ margin: 0, fontSize: 14 }}>
      Implementa <Link to={`/historia/${storyKeyOf}`}>{storyKeyOf}</Link>{title ? ` · ${title}` : ''}
    </p>
  )
}

// Card avulso do dispositivo: não é item, não tem história, não é épico nem cancelado.
const ehAvulso = (card: Card) => !card.is_item && !card.story_key && card.owner_member_id != null && card.type !== 'epico' && !card.canceled_at

// Trazer para o backlog ou ligar a uma história aberta. O seletor não salva ao trocar: Ligar confirma.
function LooseActions({ card }: { card: Card }) {
  const qc = useQueryClient()
  const [pick, setPick] = useState('')
  const backlog = useQuery({ queryKey: ['backlog'], queryFn: () => teamApi<BacklogView>('/api/backlog') })
  const sprint = useSprintBoard()
  const abertos: { key: string; title: string }[] = []
  const vistos = new Set<string>()
  const add = (key: string, title: string) => { if (!vistos.has(key)) { vistos.add(key); abertos.push({ key, title }) } }
  for (const r of backlog.data?.backlog ?? []) add(r.key, r.title)
  for (const r of backlog.data?.planned?.items ?? []) add(r.key, r.title)
  for (const r of sprint.data?.board?.items ?? []) if (r.state !== 'concluido') add(r.key, r.title)
  const refresh = (story?: string) => Promise.all([
    qc.invalidateQueries({ queryKey: ['card', card.key] }),
    qc.invalidateQueries({ queryKey: ['backlog'] }),
    qc.invalidateQueries({ queryKey: sprintBoardKey }),
    qc.invalidateQueries({ queryKey: ['cards'] }),
    ...(story ? [qc.invalidateQueries({ queryKey: storyKey(story) }), qc.invalidateQueries({ queryKey: ['card', story] })] : []),
  ])
  const bring = useMutation({
    mutationFn: () => teamApi(`/api/cards/${card.key}/backlog`, { method: 'POST' }),
    onSuccess: () => refresh(),
  })
  const link = useMutation({
    mutationFn: (story: string) => teamApi(`/api/cards/${card.key}`, { method: 'PATCH', body: { story_key: story } }),
    onSuccess: (_d, story) => refresh(story),
  })
  const busy = bring.isPending || link.isPending
  const error = bring.isError ? errText(bring.error) : link.isError ? errText(link.error) : ''
  return (
    <section style={panel} aria-label="Card avulso">
      <h2 style={{ fontSize: 15 }}>Card avulso</h2>
      <p style={{ margin: 0, color: 'var(--text-2)', fontSize: 13 }}>Este card veio do dispositivo e ainda não está no produto.</p>
      <div>
        <button type="button" style={btnPrimary} disabled={busy} onClick={() => { link.reset(); bring.mutate() }}>Trazer para o backlog</button>
      </div>
      <label style={label} htmlFor="ligar-historia">Ligar a uma história</label>
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <select id="ligar-historia" style={input} value={pick} onChange={(e) => setPick(e.target.value)}>
          <option value="">Escolha a história</option>
          {abertos.map((o) => <option key={o.key} value={o.key}>{o.key} · {o.title}</option>)}
        </select>
        <button type="button" style={btn} disabled={busy || pick === ''} onClick={() => { bring.reset(); link.mutate(pick) }}>Ligar</button>
      </div>
      <ErrorLine text={error} />
    </section>
  )
}

export function CardPage() {
  const { key = '' } = useParams()
  const q = useQuery(cardDetailQuery(key))
  const me = useMe().data
  if (q.isPending) return <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  const detail = q.data
  const card = detail.card
  if (card.is_item) return <Navigate to={`/historia/${encodeURIComponent(card.key)}`} replace />
  const col = COLUMNS.find((c) => c.id === card.column)?.label ?? card.column
  const canEdit = podeEditar(me, card)
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, maxWidth: 820 }}>
      <Link to="/agentes" style={{ fontSize: 13 }}>← Board</Link>
      <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
        <span className="mono" style={{ color: 'var(--text-2)' }}>{card.key}</span>
        <span className="badge">{col}</span>
        {card.canceled_at && <span className="badge">cancelado</span>}
      </div>
      {card.story_key && <ImplementsLine storyKeyOf={card.story_key} />}
      <SyncNotice />
      {ehAvulso(card) && pode(me, 'editar_backlog') && <LooseActions card={card} />}
      <section style={panel} aria-label="Do produto">
        <h2 style={{ fontSize: 15 }}>Do produto</h2>
        <ProductField id="title" text="Título" field={card.title} limit={LIMITS.title} multiline={false} cardKey={card.key} names={detail.members_by_id} canEdit={canEdit} />
        <ProductField id="goal" text="Objetivo" field={card.goal} limit={LIMITS.long} multiline cardKey={card.key} names={detail.members_by_id} canEdit={canEdit} />
        <ProductField id="done_when" text="Pronto quando" field={card.done_when} limit={LIMITS.long} multiline cardKey={card.key} names={detail.members_by_id} canEdit={canEdit} />
        <Assignee card={card} names={detail.members_by_id} canEdit={canEdit} />
        {canEdit && <PasteOnCard card={card} />}
        <CopyMarkdown cardKey={card.key} />
        <Cancel card={card} me={me} />
      </section>
      <Classification key={`${card.type}|${card.priority}|${card.points}|${card.parent_id}|${(card.labels ?? []).join()}`} card={card} me={me} />
      {card.column === 'revisao' && !card.canceled_at && (pode(me, 'aceitar') || pode(me, 'devolver')) && <ReviewActions card={card} me={me} />}
      <DevSection card={card} />
      <Questions detail={detail} />
      <History detail={detail} />
    </div>
  )
}
