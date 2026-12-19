import { useId, useState } from 'react'
import { errText, teamApi } from '../api'
import { doAgente } from '../activity'
import { copyText } from '../clipboard'
import { origemCurta } from '../origin'
import { useStoryMutation } from '../queries'
import { horaCurta } from '../signal'
import { LIMITS, type Card, type Member, type Question, type StoryView } from '../types'
import { Badge, Button, ErrorLine, Panel, agente, ultimoAgente } from '../ui'
import '../styles/story.css'

// Card de dispositivo: tem dono; a resposta só chega a ele com a descida (fatia 4).
const cardDeDispositivo = (c: Card | undefined) => !!c && (c.owner_member_id != null || !!c.local_key)
const chaveDo = (c: Card | undefined) => c?.local_key || c?.key || ''
const respondida = (q: Question) => q.answered_at != null || q.answer !== ''

// Markdown para o PO colar no próprio assistente (D18): história, critérios e a pergunta.
export function markdownDaPergunta(s: StoryView, q: Question): string {
  const titulo = q.from_device || doAgente(q.origin) ? 'Pergunta do agente' : 'Pergunta para produto'
  return `${s.markdown.trimEnd()}\n\n## ${titulo}\n\n${q.text.trim()}\n\nAjude a responder esta pergunta com base na história e nos critérios acima.\n`
}

function Pergunta({ s, q, card, nomeDe, poNome, tz, now }: {
  s: StoryView; q: Question; card: Card | undefined; nomeDe: (id: number | null | undefined) => string; poNome: string; tz?: string; now: Date
}) {
  const id = useId()
  const [resposta, setResposta] = useState('')
  const [copia, setCopia] = useState<'' | 'ok' | 'fail'>('')
  const responder = useStoryMutation(s.item.key, (answer: string) =>
    teamApi(`/api/questions/${q.id}/answer`, { method: 'POST', body: { answer } }))
  const doAg = q.from_device || doAgente(q.origin)
  const chave = chaveDo(card)
  const hora = horaCurta(q.asked_at ?? q.created_at, tz, now)
  const ag = agente(ultimoAgente(card))?.nome ?? 'agente'
  const cabeca = doAg
    ? `${ag} de ${nomeDe(card?.owner_member_id ?? q.author_id)}${chave ? ` · ${chave}` : ''} · ${hora}`
    : `${nomeDe(q.author_id)} · ${origemCurta(q.origin)} · ${hora}`
  const corAg = doAg ? agente(ultimoAgente(card))?.cor : undefined
  const fechada = respondida(q)
  const estado = fechada ? 'respondida'
    : q.addressed_to === 'dev' ? 'esperando o dev'
      : poNome ? `esperando ${poNome}` : 'esperando produto'
  const aberta = !fechada && q.addressed_to === 'product'
  // A resposta escrita no dispositivo não viaja; a de produto espera a descida (P6).
  const aCaminho = fechada && cardDeDispositivo(card) && !doAgente(q.answer_origin)

  async function copiar() {
    setCopia((await copyText(markdownDaPergunta(s, q))) ? 'ok' : 'fail')
  }

  return (
    <li className={aberta ? 'team-q-card team-q-card-open' : 'team-q-card'}>
      <div className="team-q-head">
        {/* A cor do agente é dado: entra em linha. */}
        <span className="team-q-who" style={corAg ? { color: corAg } : undefined}>{cabeca}</span>
        <Badge tone={fechada ? 'ok' : 'warn'} className="team-q-state">{estado}</Badge>
      </div>
      <span className="team-pre">{q.text}</span>
      {fechada && (
        <div className="team-q-answer">
          <span className="team-note">{`${nomeDe(q.answered_by)}${q.answered_at ? ` · ${horaCurta(q.answered_at, tz, now)}` : ''}`}</span>
          <span className="team-pre">{q.answer}</span>
          {aCaminho && <span className="team-note">{`a caminho do ${chave}`}</span>}
        </div>
      )}
      {aberta && (
        <>
          <label className="team-field-label" htmlFor={`${id}-resp`}>Sua resposta</label>
          <textarea id={`${id}-resp`} className="team-input" maxLength={LIMITS.question} value={resposta} data-unsaved={resposta !== '' || undefined}
            placeholder="Escreva para o agente e para o dev…" onChange={(e) => setResposta(e.target.value)} />
          <ErrorLine text={responder.isError ? errText(responder.error) : ''} />
          <div className="team-actions">
            <Button variant="primary" disabled={responder.isPending || resposta.trim() === ''}
              onClick={() => responder.mutate(resposta, { onSuccess: () => setResposta('') })}>Responder e enviar ao card</Button>
            <Button onClick={copiar}>Perguntar ao meu agente</Button>
            {copia === 'ok' && <span role="status" className="team-note team-note-ok">Copiado; cole no seu assistente</span>}
            {copia === 'fail' && <span role="status" className="team-note team-note-warn">Não foi possível copiar; use Copiar como markdown na lateral.</span>}
          </div>
        </>
      )}
    </li>
  )
}

// "Perguntar ao dev": vai para o card de implementação mais recente (o primeiro de impl,
// que o servidor manda do mais recente ao mais antigo); sem card, fica no item (P10).
function PerguntarAoDev({ s }: { s: StoryView }) {
  const alvo: Card = s.impl[0] ?? s.item
  const id = useId()
  const [aberto, setAberto] = useState(false)
  const [texto, setTexto] = useState('')
  const enviar = useStoryMutation(s.item.key, (text: string) =>
    teamApi(`/api/cards/${encodeURIComponent(alvo.key)}/questions`, { method: 'POST', body: { text, addressed_to: 'dev' } }))
  const fechar = () => { enviar.reset(); setTexto(''); setAberto(false) }
  if (!aberto) {
    return <Button size="sm" className="team-self-start" onClick={() => setAberto(true)}>Perguntar ao dev</Button>
  }
  return (
    <div className="team-story-form">
      <label className="team-field-label" htmlFor={`${id}-dev`}>Pergunta para o dev</label>
      <span id={`${id}-dica`} className="team-note">{`vai para ${chaveDo(alvo)}`}</span>
      <textarea id={`${id}-dev`} aria-describedby={`${id}-dica`} autoFocus className="team-input" maxLength={LIMITS.question}
        value={texto} data-unsaved={texto !== '' || undefined} onChange={(e) => setTexto(e.target.value)} />
      <ErrorLine text={enviar.isError ? errText(enviar.error) : ''} />
      <div className="team-actions">
        <Button variant="primary" disabled={enviar.isPending || texto.trim() === ''}
          onClick={() => enviar.mutate(texto, { onSuccess: fechar })}>Enviar ao dev</Button>
        <Button disabled={enviar.isPending} onClick={fechar}>Cancelar</Button>
      </div>
    </div>
  )
}

// Perguntas entre produto e dev (Tela 3): do item e dos cards de implementação, da
// mais recente para a mais antiga. Perguntar e responder não estão na lista da R9:
// qualquer membro pode, sem ação em me.can.
export function Questions({ s, membros, poId, tz, now = new Date() }: {
  s: StoryView; membros: Member[]; poId: number | null | undefined; tz?: string; now?: Date
}) {
  const nomeDe = (id: number | null | undefined) => (id == null ? 'alguém' : membros.find((m) => m.id === id)?.name ?? `membro ${id}`)
  const cards = new Map<number, Card>([[s.item.id, s.item], ...s.impl.map((c) => [c.id, c] as [number, Card])])
  const poNome = poId == null ? '' : membros.find((m) => m.id === poId)?.name ?? ''
  return (
    <Panel aria-label="Perguntas entre produto e dev" title="Perguntas entre produto e dev"
      actions={<span className="team-note">a resposta volta para o card do agente</span>}>
      {s.questions.length === 0 && <p className="team-note">Nenhuma pergunta ainda.</p>}
      {s.questions.length > 0 && (
        <ul className="team-q-list">
          {s.questions.map((q) => (
            <Pergunta key={q.id} s={s} q={q} card={cards.get(q.card_id)} nomeDe={nomeDe} poNome={poNome} tz={tz} now={now} />
          ))}
        </ul>
      )}
      {!s.item.canceled_at && <PerguntarAoDev s={s} />}
    </Panel>
  )
}
