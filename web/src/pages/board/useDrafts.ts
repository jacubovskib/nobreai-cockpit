import { useEffect, useRef, useState } from 'react'

export type Field = 'title' | 'goal' | 'done_when' | 'assignee' | 'points'
export type Values = Record<Field, string>

// Uma gravação recusada quando o painel já não estava na tela.
export type Lost = { label: string; message: string; text: string }

export const FIELD_LABEL: Values = {
  title: 'Título', goal: 'Objetivo', done_when: 'Pronto quando', assignee: 'Pessoa', points: 'Pontos',
}
const FIELDS = Object.keys(FIELD_LABEL) as Field[]

// O valor a gravar; null = inválido, o campo volta ao anterior.
function normalize(f: Field, raw: string): string | null {
  if (f === 'title') return raw.trim() || null
  if (f === 'assignee') return raw.trim()
  if (f === 'points') {
    const s = raw.trim().replace(',', '.')
    if (s === '') return ''
    const n = Number(s)
    return Number.isFinite(n) && n >= 0 ? String(n) : null
  }
  return raw
}

const toBody = (f: Field, v: string) => ({ [f]: f !== 'points' ? v : v === '' ? null : Number(v) })

// useDrafts guarda um rascunho por campo de texto. O rascunho só acompanha o
// servidor quando o valor do próprio campo muda e não há nada digitado nele.
// Ao desmontar, grava o que sobrou. Tudo em refs: quem chama depois (resposta
// atrasada, desmontagem) precisa ver o texto atual.
export function useDrafts(
  server: Values,
  send: (body: Record<string, unknown>) => Promise<unknown>,
  onLost: (lost: Lost) => void,
) {
  const draft = useRef<Values>({ ...server })
  const saved = useRef<Values>({ ...server }) // o que o servidor tem
  const seen = useRef<Values>({ ...server }) // o último valor recebido por props
  const pending = useRef<Partial<Record<Field, { value: string; done: Promise<boolean> }>>>({})
  const alive = useRef(true)
  const discarded = useRef(false)
  const [, setTick] = useState(0)
  const [refused, setRefused] = useState<Partial<Values>>({})
  const render = () => setTick((n) => n + 1)

  const set = (f: Field, value: string) => { draft.current[f] = value; render() }
  const accept = (f: Field) => setRefused((r) => {
    if (r[f] === undefined) return r
    const next = { ...r }
    delete next[f]
    return next
  })
  // O que o servidor vai ter quando o que está a caminho chegar.
  const target = (f: Field) => pending.current[f]?.value ?? saved.current[f]

  useEffect(() => {
    for (const f of FIELDS) {
      if (server[f] === seen.current[f]) continue
      // Com gravação a caminho o valor que chega pode ser o eco da anterior.
      if (!pending.current[f] && draft.current[f] === saved.current[f]) draft.current[f] = server[f]
      seen.current[f] = saved.current[f] = server[f]
    }
    render()
  }, FIELDS.map((f) => server[f]))

  // Grava um campo (ao sair dele ou ao fechar). Responde false se foi recusado.
  const commit = (f: Field): Promise<boolean> => {
    const inFlight = pending.current[f]?.done
    const raw = draft.current[f]
    // Campo não mexido não é normalizado nem reenviado.
    const value = raw === target(f) ? raw : normalize(f, raw) ?? target(f)
    if (value !== raw) set(f, value)
    if (value === target(f)) {
      if (!inFlight) accept(f)
      return inFlight ?? Promise.resolve(true)
    }
    const done: Promise<boolean> = send(toBody(f, value)).then(
      () => { saved.current[f] = value; accept(f); return true },
      (e: Error) => {
        if (alive.current) setRefused((r) => ({ ...r, [f]: e.message }))
        else if (!discarded.current) onLost({ label: FIELD_LABEL[f], message: e.message, text: value })
        return false
      },
    ).finally(() => { if (pending.current[f]?.done === done) delete pending.current[f] })
    pending.current[f] = { value, done }
    return done
  }

  const dirty = () => FIELDS.some((f) => pending.current[f] !== undefined || draft.current[f] !== saved.current[f])
  const flush = () => Promise.all(FIELDS.map(commit)).then((ok) => ok.every(Boolean))
  const discard = () => { discarded.current = true }

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
      if (!discarded.current) void flush()
    }
  }, [])

  return { value: draft.current, set, commit, dirty, flush, discard, refused, alive }
}
