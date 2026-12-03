import { useId, useState, type CSSProperties } from 'react'
import { errText, teamApi } from '../api'
import { doAgente } from '../activity'
import { copyText } from '../clipboard'
import { origemCurta } from '../origin'
import { useStoryMutation } from '../queries'
import { horaCurta } from '../signal'
import { LIMITS, type Card, type Member, type Question, type StoryView } from '../types'
import { ErrorLine, agente, btn, btnPrimary, input, label, panel, ultimoAgente } from '../ui'

const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }
const mini: CSSProperties = { ...btn, minHeight: 30, padding: '0 10px' }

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
    <li style={{ listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 6, padding: 10, border: '1px solid var(--border)', borderRadius: 8 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
        <span style={{ ...sub, color: doAg ? agente(ultimoAgente(card))?.cor ?? 'var(--text-2)' : 'var(--text-2)' }}>{cabeca}</span>
        <span style={{ ...sub, marginLeft: 'auto', color: fechada ? 'var(--ok)' : 'var(--warn)' }}>{estado}</span>
      </div>
      <span style={{ whiteSpace: 'pre-wrap' }}>{q.text}</span>
      {fechada && (
        <div style={{ borderLeft: '3px solid var(--ok)', paddingLeft: 10, display: 'flex', flexDirection: 'column', gap: 2 }}>
          <span style={sub}>{`${nomeDe(q.answered_by)}${q.answered_at ? ` · ${horaCurta(q.answered_at, tz, now)}` : ''}`}</span>
          <span style={{ whiteSpace: 'pre-wrap' }}>{q.answer}</span>
          {aCaminho && <span style={sub}>{`a caminho do ${chave}`}</span>}
        </div>
      )}
      {aberta && (
        <>
          <label style={label} htmlFor={`${id}-resp`}>Sua resposta</label>
          <textarea id={`${id}-resp`} style={{ ...input, minHeight: 70 }} maxLength={LIMITS.question} value={resposta}
            placeholder="Escreva para o agente e para o dev…" onChange={(e) => setResposta(e.target.value)} />
          <ErrorLine text={responder.isError ? errText(responder.error) : ''} />
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
            <button type="button" style={btnPrimary} disabled={responder.isPending || resposta.trim() === ''}
              onClick={() => responder.mutate(resposta, { onSuccess: () => setResposta('') })}>Responder e enviar ao card</button>
            <button type="button" style={btn} onClick={copiar}>Perguntar ao meu agente</button>
            {copia === 'ok' && <span role="status" style={{ ...sub, color: 'var(--ok)' }}>Copiado; cole no seu assistente</span>}
            {copia === 'fail' && <span role="status" style={{ ...sub, color: 'var(--warn)' }}>Não foi possível copiar; use Copiar como markdown na lateral.</span>}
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
    return <button type="button" style={{ ...mini, alignSelf: 'flex-start' }} onClick={() => setAberto(true)}>Perguntar ao dev</button>
  }
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <label style={label} htmlFor={`${id}-dev`}>Pergunta para o dev</label>
      <span id={`${id}-dica`} style={sub}>{`vai para ${chaveDo(alvo)}`}</span>
      <textarea id={`${id}-dev`} aria-describedby={`${id}-dica`} autoFocus style={{ ...input, minHeight: 70 }} maxLength={LIMITS.question}
        value={texto} onChange={(e) => setTexto(e.target.value)} />
      <ErrorLine text={enviar.isError ? errText(enviar.error) : ''} />
      <div style={{ display: 'flex', gap: 8 }}>
        <button type="button" style={btnPrimary} disabled={enviar.isPending || texto.trim() === ''}
          onClick={() => enviar.mutate(texto, { onSuccess: fechar })}>Enviar ao dev</button>
        <button type="button" style={btn} disabled={enviar.isPending} onClick={fechar}>Cancelar</button>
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
    <section aria-label="Perguntas entre produto e dev" style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', gap: 8 }}>
        <h2 style={{ margin: 0, fontSize: 15 }}>Perguntas entre produto e dev</h2>
        <span style={sub}>a resposta volta para o card do agente</span>
      </div>
      {s.questions.length === 0 && <p style={{ ...sub, margin: 0 }}>Nenhuma pergunta ainda.</p>}
      {s.questions.length > 0 && (
        <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
          {s.questions.map((q) => (
            <Pergunta key={q.id} s={s} q={q} card={cards.get(q.card_id)} nomeDe={nomeDe} poNome={poNome} tz={tz} now={now} />
          ))}
        </ul>
      )}
      {!s.item.canceled_at && <PerguntarAoDev s={s} />}
    </section>
  )
}
