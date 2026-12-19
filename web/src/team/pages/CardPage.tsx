import { useState } from 'react'
import { Link, Navigate, useParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi, teamFetch } from '../api'
import { PasteMarkdown, type Parsed } from '../PasteMarkdown'
import { cardDetailQuery, sprintBoardKey, storyKey, useMe, useMembers, useSprintBoard } from '../queries'
import { COLUMNS, LIMITS, type BacklogView, type Card, type CardDetail, type CardType, type DevSession, type Member, type Me, type Priority, type Question } from '../types'
import {
  Badge, Button, ClassFields, CUSTO_RESTRITO, ErrorLine, PRIORITY_LABEL, Panel, SOON_2B, SyncNotice, TYPE_ICON, TYPE_LABEL, VEM_DO_DEV,
  doDispositivo, draftOf, duration, parsePoints, pode, splitLabels, usd, useEpics, when,
} from '../ui'
import '../styles/story.css'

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
    <div className="team-field">
      <label className="team-field-label" htmlFor={`f-${id}`}>{text}</label>
      <Tag id={`f-${id}`} className={multiline ? 'team-input team-area-md' : 'team-input'} value={draft} maxLength={limit} readOnly={!canEdit}
        onChange={(e) => setDraft(e.target.value)} />
      <div className="team-field-foot">
        {canEdit && (
          <Button size="sm" disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
            Salvar {text.toLowerCase()}
          </Button>
        )}
        <span className="team-note">
          editado por {nameOf(names, field.updated_by)} ({field.origin}) em {when(field.updated_at)}
        </span>
      </div>
      {stale && <p role="status" className="team-text team-text-warn">Este campo mudou no servidor; salve para sobrescrever ou recarregue.</p>}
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
    <div className="team-field">
      <label className="team-field-label" htmlFor="f-resp">Responsável</label>
      <select id="f-resp" className="team-input" value={card.assignee_id ?? ''} disabled={card.synced || !canEdit}
        aria-describedby={card.synced ? 'f-resp-aviso' : undefined}
        onChange={(e) => change.mutate(e.target.value === '' ? null : Number(e.target.value))}>
        <option value="">sem responsável</option>
        {list.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
      </select>
      {card.synced && <span id="f-resp-aviso" className="team-note">{SOON_2B}</span>}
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
    <Panel aria-label="Classificação" title="Classificação">
      {doDev ? (
        <>
          <dl className="team-kv">
            <dt>Tipo</dt><dd>{TYPE_ICON[card.type]} {TYPE_LABEL[card.type]}</dd>
            <dt>Prioridade</dt><dd>{PRIORITY_LABEL[card.priority]}</dd>
            <dt>Pontos</dt><dd>{card.points == null ? 'sem pontos' : card.points.toLocaleString('pt-BR')}</dd>
            <dt>Labels</dt><dd>{(card.labels ?? []).join(', ') || 'sem labels'}</dd>
            <dt>Épico</dt>
            <dd>{card.parent_key ? <Link to={`/card/${card.parent_key}`}>{card.parent_key}</Link> : 'sem épico'}</dd>
          </dl>
          <span className="team-note">{VEM_DO_DEV}</span>
        </>
      ) : (
        <>
          <ClassFields draft={draft} onChange={setDraft} epics={epics}
            show={{ type: canEdit, priority: canEdit, labels: canEdit, epic: canEdit, points: canEstimate }} />
          {card.parent_key && <span className="team-note">Épico atual: <Link to={`/card/${card.parent_key}`}>{card.parent_key}</Link></span>}
          <ErrorLine text={error} />
          {(canEdit || canEstimate) && (
            <Button variant="primary" className="team-self-start" disabled={save.isPending}
              onClick={() => { setError(''); save.mutate() }}>Salvar classificação</Button>
          )}
        </>
      )}
      {card.type === 'epico' && (
        <div>
          <h3 className="team-subhead">Filhas</h3>
          {(card.children ?? []).length === 0 ? <span className="team-note">sem filhas</span> : (
            <ul className="team-bullets">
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
    </Panel>
  )
}

function DevGroup({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div>
      <strong className="team-subhead">{title}</strong>
      <ul className="team-bullets">{children}</ul>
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
    <Panel aria-label="Do dev" title="Do dev">
      {!has && <p className="team-text team-muted">ainda sem notícia do Cockpit do dev</p>}
      {card.sync_stopped_at && <p className="team-text team-text-warn">⚠ sem sincronização desde {when(card.sync_stopped_at)}</p>}
      {d.last_seen && <p className="team-text">Última notícia: {when(d.last_seen)}</p>}
      {marks.length > 0 && (
        <p className="team-text team-inline">
          {marks.map((m) => <Badge key={m} tone="warn">{m}</Badge>)}
        </p>
      )}
      {d.where_stopped && <p className="team-text team-pre">Onde parei: {d.where_stopped}</p>}
      {d.how_to_test && <p className="team-text team-pre">Como testar: {d.how_to_test}</p>}
      {d.branch && <p className="team-text">Branch: <span className="team-mono">{d.branch}</span></p>}
      {d.cost_restricted
        ? <p className="team-text">Custo: {CUSTO_RESTRITO}</p>
        : d.cost_usd != null && <p className="team-text">Custo: {usd(d.cost_usd)}</p>}
      {d.decisions.length > 0 && (
        <DevGroup title="Decisões">
          {d.decisions.map((x, i) => <li key={i}>{x.what} — {x.why}</li>)}
        </DevGroup>
      )}
      {d.files.length > 0 && (
        <DevGroup title="Arquivos essenciais">
          {d.files.map((f, i) => (
            <li key={i}>
              <span className="team-mono">{f.path}</span>{f.lines && ` (${f.lines})`} — {f.why}
            </li>
          ))}
        </DevGroup>
      )}
      {d.todos.length > 0 && (
        <DevGroup title="Pendências">
          {d.todos.map((t, i) => <li key={i} className="team-todo">{t.done ? '☑' : '☐'} {t.text}</li>)}
        </DevGroup>
      )}
      {d.sessions.length > 0 && (
        <DevGroup title="Sessões">
          {d.sessions.map((x, i) => <li key={i}>{sessionLine(x)}</li>)}
        </DevGroup>
      )}
    </Panel>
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
    <li className={closed ? 'team-q-card' : 'team-q-card team-q-card-open'}>
      <span className="team-q-who">
        {nameOf(names, q.author_id)} ({q.asked_by_side === 'dev' ? 'dev' : 'produto'}) para {q.addressed_to === 'dev' ? 'o dev' : 'produto'} em {when(q.created_at)}
      </span>
      <span className="team-pre">{q.text}</span>
      {closed ? (
        <span className="team-q-answer team-pre">
          {q.answer}
          <span className="team-note">
            {nameOf(names, q.answered_by)} em {q.answered_at ? when(q.answered_at) : ''}
          </span>
        </span>
      ) : q.from_device ? (
        <span className="team-note">{SOON_2B}</span>
      ) : open ? (
        <>
          <label className="team-field-label" htmlFor={`a-${q.id}`}>Resposta</label>
          <textarea id={`a-${q.id}`} className="team-input team-area-sm" maxLength={LIMITS.question} value={answer} onChange={(e) => setAnswer(e.target.value)} />
          <div className="team-actions">
            <Button variant="primary" disabled={send.isPending || answer.trim() === ''}
              onClick={() => send.mutate(undefined, { onSuccess: () => { close(); setAnswer('') } })}>Enviar resposta</Button>
            <Button disabled={send.isPending} onClick={close}>Cancelar</Button>
          </div>
          <ErrorLine text={send.isError ? errText(send.error) : ''} />
        </>
      ) : (
        <Button size="sm" className="team-self-start" onClick={() => setOpen(true)}>Responder</Button>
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
    <Panel aria-label="Perguntas" title="Perguntas">
      {detail.questions.length === 0 && <p className="team-note">Nenhuma pergunta ainda.</p>}
      <ul className="team-q-list">
        {detail.questions.map((q) => <QuestionItem key={q.id} q={q} cardKey={key} names={names} />)}
      </ul>
      <label className="team-field-label" htmlFor="nova-pergunta">Nova pergunta</label>
      <textarea id="nova-pergunta" className="team-input team-area-sm" maxLength={LIMITS.question} value={text} onChange={(e) => setText(e.target.value)} />
      <ErrorLine text={error} />
      <Button className="team-self-start" disabled={ask.isPending || text.trim() === ''} onClick={() => ask.mutate()}>
        Perguntar ao dev
      </Button>
    </Panel>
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
    <Panel aria-label="Revisão" title="Revisão">
      <div className="team-actions">
        {!approving && pode(me, 'aceitar') && <Button variant="primary" disabled={busy} onClick={() => show(true, false)}>Aprovar</Button>}
        {!returning && !approving && !epicoDaWeb && pode(me, 'devolver') && <Button disabled={busy} onClick={() => show(false, true)}>Devolver</Button>}
      </div>
      {approving && (
        <div className="team-inline">
          <span>Aprovar e mover para Concluído?</span>
          <Button variant="primary" disabled={approve.isPending} onClick={() => approve.mutate(undefined, { onSuccess: done })}>Confirmar</Button>
          <Button disabled={busy} onClick={() => show(false, false)}>Cancelar</Button>
        </div>
      )}
      {returning && (
        <>
          <label className="team-field-label" htmlFor="motivo">Motivo</label>
          <textarea id="motivo" className="team-input team-area-sm" maxLength={LIMITS.question} value={reason} onChange={(e) => setReason(e.target.value)} />
          <div className="team-actions">
            <Button variant="primary" disabled={giveBack.isPending} onClick={submitReturn}>Enviar devolução</Button>
            <Button disabled={busy} onClick={() => show(false, false)}>Cancelar</Button>
          </div>
        </>
      )}
      <ErrorLine text={error || serverError} />
    </Panel>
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
    <div className="team-field">
      <div className="team-inline">
        <Button onClick={copy}>Copiar como markdown</Button>
        {state === 'ok' && <span role="status" className="team-note team-note-ok">Copiado</span>}
      </div>
      {state === 'fail' && (
        <>
          <p role="status" className="team-text team-text-warn">Não foi possível copiar. Selecione o texto abaixo e copie.</p>
          <textarea aria-label="Markdown do card" readOnly className="team-input team-mono team-area-lg" value={md} />
        </>
      )}
      <ErrorLine text={error} />
    </div>
  )
}

type Fields = Pick<Parsed, 'title' | 'goal' | 'done_when'>

// Colar markdown no card: mostra uma prévia só com o que mudou; o PATCH leva só esses campos e só depois de confirmar.
function PasteOnCard({ card }: { card: Card }) {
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
    for (const k of ['title', 'goal', 'done_when'] as const) if (p[k] !== '' && p[k] !== cur[k]) diff[k] = p[k]
    save.reset()
    setPreview(diff)
  }
  const names: Record<keyof Fields, string> = { title: 'Título', goal: 'Objetivo', done_when: 'Pronto quando' }
  const keys = preview ? (Object.keys(preview) as (keyof Fields)[]) : []
  return (
    <div className="team-field">
      <PasteMarkdown onParsed={onParsed} disabled={save.isPending} />
      {preview && (
        <div className="team-box">
          {keys.length === 0 && <span className="team-muted">Nada mudou em relação ao card.</span>}
          {keys.map((k) => (
            <div key={k}>
              <strong className="team-subhead">{names[k]}</strong>
              <div className="team-pre">{preview[k]}</div>
            </div>
          ))}
          <div className="team-actions">
            <Button variant="primary" disabled={keys.length === 0 || save.isPending} onClick={() => save.mutate(preview, { onSuccess: discard })}>Salvar campos colados</Button>
            <Button disabled={save.isPending} onClick={discard}>Descartar</Button>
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
    <Panel aria-label="Histórico" title="Histórico">
      {detail.changes.length === 0 && <p className="team-note">Sem mudanças ainda.</p>}
      <ul className="team-plain-list">
        {[...detail.changes].reverse().map((c) => (
          <li key={c.id} className="team-history-row">
            <strong>{nameOf(names, c.member_id)}</strong>{' '}
            {c.field === 'canceled' ? <>cancelou o card em {when(c.at)} ({c.origin})</> : (
              <>
                mudou {FIELD_LABEL[c.field] ?? c.field} em {when(c.at)} ({c.origin}):
                {' '}<span className="team-muted">{val(c.field, c.old)} → {val(c.field, c.new)}</span>
              </>
            )}
          </li>
        ))}
      </ul>
    </Panel>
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
    <div className="team-inline">
      {!ask ? (
        <>
          <Button disabled={card.synced} aria-describedby={card.synced ? 'cancel-aviso' : undefined} onClick={() => setAsk(true)}>Cancelar card</Button>
          {card.synced && <span id="cancel-aviso" className="team-note">{SOON_2B}</span>}
        </>
      ) : (
        <>
          <span>Cancelar este card?</span>
          <Button variant="primary" disabled={cancel.isPending} onClick={() => cancel.mutate(undefined, { onSuccess: back })}>Confirmar cancelamento</Button>
          <Button disabled={cancel.isPending} onClick={back}>Voltar</Button>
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
    <p className="team-card-implements">
      Implementa <Link to={`/historia/${storyKeyOf}`}>{storyKeyOf}</Link>{title ? ` · ${title}` : ''}
    </p>
  )
}

// Card avulso do dispositivo (o item já foi redirecionado): sem história, não é épico nem cancelado.
const ehAvulso = (card: Card) => !card.story_key && card.owner_member_id != null && card.type !== 'epico' && !card.canceled_at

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
    <Panel aria-label="Card avulso" title="Card avulso">
      <p className="team-note">Este card veio do dispositivo e ainda não está no produto.</p>
      <div>
        <Button variant="primary" disabled={busy} onClick={() => { link.reset(); bring.mutate() }}>Trazer para o backlog</Button>
      </div>
      <label className="team-field-label" htmlFor="ligar-historia">Ligar a uma história</label>
      <div className="team-inline">
        <select id="ligar-historia" className="team-input team-grow" value={pick} onChange={(e) => setPick(e.target.value)}>
          <option value="">Escolha a história</option>
          {abertos.map((o) => <option key={o.key} value={o.key}>{o.key} · {o.title}</option>)}
        </select>
        <Button disabled={busy || pick === ''} onClick={() => { bring.reset(); link.mutate(pick) }}>Ligar</Button>
      </div>
      <ErrorLine text={error} />
    </Panel>
  )
}

export function CardPage() {
  const { key = '' } = useParams()
  const q = useQuery(cardDetailQuery(key))
  const me = useMe().data
  if (q.isPending) return <p className="team-loading">Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  const detail = q.data
  const card = detail.card
  if (card.is_item) return <Navigate to={`/historia/${encodeURIComponent(card.key)}`} replace />
  const col = COLUMNS.find((c) => c.id === card.column)?.label ?? card.column
  const canEdit = podeEditar(me, card)
  const revisar = card.column === 'revisao' && !card.canceled_at && (pode(me, 'aceitar') || pode(me, 'devolver'))
  // Mesma moldura da história: cabeçalho, faixa de metadados, coluna principal e lateral.
  return (
    <div className="team-page">
      <div className="team-story-detail">
        <header className="team-story-head">
          <Link to="/agentes" className="team-card-back">← Board</Link>
          <div className="team-story-chips">
            <Badge className="team-mono">{card.key}</Badge>
            <Badge tone="brand">{col}</Badge>
            {card.canceled_at && <Badge tone="warn">cancelado</Badge>}
          </div>
          <h1 className="team-page-title team-story-title">{card.title.value}</h1>
          <div role="group" aria-label="Metadados" className="team-meta-ribbon">
            <span className="team-meta-pill"><span aria-hidden="true">{TYPE_ICON[card.type]}</span> {TYPE_LABEL[card.type]}</span>
            <span className="team-meta-pill">{`Prioridade ${PRIORITY_LABEL[card.priority].toLowerCase()}`}</span>
            <span className="team-meta-pill">{`Pontos ${card.points == null ? '?' : card.points.toLocaleString('pt-BR')}`}</span>
            <span className="team-meta-pill team-meta-pill-plain">{`Criado em ${when(card.created_at)}`}</span>
          </div>
          {card.story_key && <ImplementsLine storyKeyOf={card.story_key} />}
          <SyncNotice />
        </header>
        <div className="team-story-grid">
          <div className="team-story-col">
            {ehAvulso(card) && pode(me, 'editar_backlog') && <LooseActions card={card} />}
            <Panel aria-label="Do produto" title="Do produto">
              <ProductField id="title" text="Título" field={card.title} limit={LIMITS.title} multiline={false} cardKey={card.key} names={detail.members_by_id} canEdit={canEdit} />
              <ProductField id="goal" text="Objetivo" field={card.goal} limit={LIMITS.long} multiline cardKey={card.key} names={detail.members_by_id} canEdit={canEdit} />
              <ProductField id="done_when" text="Pronto quando" field={card.done_when} limit={LIMITS.long} multiline cardKey={card.key} names={detail.members_by_id} canEdit={canEdit} />
              <Assignee card={card} names={detail.members_by_id} canEdit={canEdit} />
              {canEdit && <PasteOnCard card={card} />}
              <CopyMarkdown cardKey={card.key} />
              <Cancel card={card} me={me} />
            </Panel>
            <Questions detail={detail} />
            <History detail={detail} />
          </div>
          <aside aria-label="Lateral do card" className="team-story-col">
            {revisar && <ReviewActions card={card} me={me} />}
            <Classification key={`${card.type}|${card.priority}|${card.points}|${card.parent_id}|${(card.labels ?? []).join()}`} card={card} me={me} />
            <DevSection card={card} />
          </aside>
        </div>
      </div>
    </div>
  )
}
