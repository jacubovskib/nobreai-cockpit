import { useId, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { errText, teamApi } from '../../api'
import { doAgente } from '../../activity'
import { IconQuestion, IconSend } from '../../icons'
import { useStoryMutation } from '../../queries'
import { horaCurta } from '../../signal'
import { LIMITS, type Card, type Member, type Question, type SprintBoardItem, type StoryView } from '../../types'
import { Badge, Button, ErrorLine, Panel, buttonClass, ultimoAgente } from '../../ui'
import { AgentTag } from './AgentTag'
import { useStories } from './queries'

const plural = (n: number, um: string, varios: string) => `${n} ${n === 1 ? um : varios}`
const aberta = (q: Question) => q.addressed_to === 'product' && q.answered_at == null && q.answer === ''
const quando = (q: Question) => q.asked_at ?? q.created_at
const linkHistoria = (key: string) => `/historia/${encodeURIComponent(key)}`

// Uma pergunta aberta com a resposta na própria linha. Responder não está na
// lista de ações de me.can: o servidor aceita de qualquer membro logado.
function Pergunta({ s, q, nomeDe, tz, now }: { s: StoryView; q: Question; nomeDe: (id: number | null | undefined) => string; tz?: string; now: Date }) {
  const id = useId()
  const [resposta, setResposta] = useState('')
  // Ao terminar recarrega a história, o sprint e os cards: a pergunta sai da fila.
  const responder = useStoryMutation(s.item.key, (answer: string) =>
    teamApi(`/api/questions/${q.id}/answer`, { method: 'POST', body: { answer } }))
  const card: Card | undefined = [s.item, ...s.impl].find((c) => c.id === q.card_id)
  const doAg = q.from_device || doAgente(q.origin)
  const autor = nomeDe(doAg ? card?.owner_member_id ?? q.author_id : q.author_id)
  const chaveLocal = card?.local_key ?? ''

  function enviar(e: FormEvent) {
    e.preventDefault()
    if (responder.isPending || resposta.trim() === '') return
    responder.mutate(resposta, { onSuccess: () => setResposta('') })
  }

  return (
    <li className="team-pulse-action">
      <div className="team-pulse-action-head">
        <Badge tone="warn"><IconQuestion size={12} />{doAg ? 'Agente esperando produto' : 'Esperando produto'}</Badge>
        {doAg && <AgentTag agent={ultimoAgente(card)} />}
        <span className="team-muted">{doAg ? `de ${autor}` : autor}</span>
        <span className="team-mono team-faint">{chaveLocal ? `${s.item.key} → ${chaveLocal}` : s.item.key}</span>
        <span className="team-pulse-time">{horaCurta(quando(q), tz, now)}</span>
      </div>
      <Link to={linkHistoria(s.item.key)} className="team-pulse-action-title">{s.item.title.value}</Link>
      <p className="team-pulse-question">{q.text}</p>
      <form className="team-pulse-answer" onSubmit={enviar}>
        <label className="team-sr-only" htmlFor={`${id}-r`}>{`Resposta para ${s.item.key}`}</label>
        <input id={`${id}-r`} className="team-input" maxLength={LIMITS.question} value={resposta} autoComplete="off"
          placeholder="Responder ao agente e ao dev…" onChange={(e) => setResposta(e.target.value)} />
        <Button type="submit" variant="primary" icon={<IconSend size={13} />} disabled={responder.isPending || resposta.trim() === ''}>
          Enviar resposta
        </Button>
        <Link to={linkHistoria(s.item.key)} className={buttonClass('ghost')}>Abrir história</Link>
      </form>
      <ErrorLine text={responder.isError ? errText(responder.error) : ''} />
    </li>
  )
}

// Fila de decisão de produto: perguntas abertas para produto nos itens do sprint
// que o resumo marca com product_questions > 0. O texto vem da história de cada item.
export function Fila({ itens, membros, tz, now }: { itens: SprintBoardItem[]; membros: Member[]; tz?: string; now: Date }) {
  const comPergunta = itens.filter((i) => i.product_questions > 0)
  const historias = useStories(comPergunta.map((i) => i.key))
  const nomeDe = (id: number | null | undefined) => (id == null ? 'alguém' : membros.find((m) => m.id === id)?.name ?? `membro ${id}`)

  const perguntas = historias
    .flatMap((h) => (h.data ? h.data.questions.filter(aberta).map((q) => ({ s: h.data, q })) : []))
    .sort((a, b) => quando(a.q).localeCompare(quando(b.q)))
  // Histórias que não carregaram: sem o texto, sobra o número do resumo e o link.
  // Recarga que falha com a história em cache não conta: as perguntas dela já estão acima.
  const semTexto = comPergunta.filter((_, n) => historias[n]?.isError && !historias[n]?.data)
  const carregando = historias.some((h) => h.isPending)
  const total = perguntas.length + semTexto.reduce((n, i) => n + i.product_questions, 0)
  // Histórias que o agente declarou prontas: decisão de produto também (aceitar ou devolver).
  // Com pergunta aberta a história já está na fila acima; não repete.
  const revisoes = itens.filter((i) => i.state === 'revisao' && i.product_questions === 0)

  return (
    <Panel aria-label="Fila de decisão de produto" title="Fila de decisão de produto"
      actions={total > 0 || revisoes.length > 0 ? (
        <>
          {total > 0 && <Badge tone="warn">{plural(total, 'pergunta', 'perguntas')}</Badge>}
          {revisoes.length > 0 && <Badge tone="review">{plural(revisoes.length, 'revisão', 'revisões')}</Badge>}
        </>
      ) : undefined}>
      {carregando && <p className="team-pulse-note">Carregando perguntas…</p>}
      {!carregando && total === 0 && <p className="team-pulse-note">Nenhuma pergunta esperando produto.</p>}
      {(total > 0 || revisoes.length > 0) && (
        <ul className="team-pulse-list">
          {perguntas.map(({ s, q }) => <Pergunta key={q.id} s={s} q={q} nomeDe={nomeDe} tz={tz} now={now} />)}
          {semTexto.map((i) => (
            <li key={i.key} className="team-pulse-action">
              <div className="team-pulse-action-head">
                <Badge tone="warn"><IconQuestion size={12} />{plural(i.product_questions, 'pergunta esperando produto', 'perguntas esperando produto')}</Badge>
                <span className="team-mono team-faint">{i.key}</span>
              </div>
              <Link to={linkHistoria(i.key)} className="team-pulse-action-title">{i.title}</Link>
              <p className="team-pulse-note">Não foi possível carregar as perguntas aqui. <Link to={linkHistoria(i.key)}>Abrir história</Link></p>
            </li>
          ))}
          {revisoes.map((i) => (
            <li key={`rev-${i.key}`} className="team-pulse-action team-pulse-review">
              <div className="team-pulse-action-head">
                <Badge tone="review">Pronta para aceite</Badge>
                <span className="team-mono team-faint">{i.key}</span>
                {i.agent && <AgentTag agent={i.agent} />}
                <span className="team-pulse-time">{i.points == null ? 'sem estimativa' : `${i.points} pts`}</span>
              </div>
              <Link to={linkHistoria(i.key)} className="team-pulse-action-title">{i.title}</Link>
              <div className="team-pulse-review-foot">
                <Link to={linkHistoria(i.key)} className={buttonClass()}>Revisar</Link>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
