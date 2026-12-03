import { useState, type CSSProperties } from 'react'
import { errText, teamApi } from '../api'
import { useStoryMutation } from '../queries'
import { LIMITS, type Criterion, type Me, type StoryView } from '../types'
import { ErrorLine, btn, btnPrimary, input, panel, pode } from '../ui'

const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }
const mini: CSSProperties = { ...btn, minHeight: 30, padding: '0 10px' }

// Nota do critério (Tela 3): marcado, "aceito por {quem marcou}"; sem marca, a nota do
// agente ou, sem ela, "falta aceite de produto". "verificado pelo agente" chega na fatia 4.
function nota(c: Criterion, nomeDe: (id: number) => string) {
  if (c.checked_at) return `aceito por ${c.checked_by == null ? 'alguém' : nomeDe(c.checked_by)}`
  return c.note.trim() || 'falta aceite de produto'
}

type Linha = { k: number; id?: number; text: string }

// Critérios de aceite: "N de M", checkbox que marca e desmarca, e a edição da
// lista inteira (texto, ordem, novos e removidos) pelo PUT existente.
export function Criteria({ s, me, nomeDe }: { s: StoryView; me: Me | undefined; nomeDe: (id: number) => string }) {
  const key = s.item.key
  const cancelado = !!s.item.canceled_at
  const lista = s.criteria
  const feitos = lista.filter((c) => c.checked_at).length
  const [linhas, setLinhas] = useState<Linha[] | null>(null)
  const [prox, setProx] = useState(0)
  const marcar = useStoryMutation(key, ({ id, checked }: { id: number; checked: boolean }) =>
    teamApi(`/api/criteria/${id}/check`, { method: 'POST', body: { checked } }))
  const salvar = useStoryMutation(key, (body: { id?: number; text: string }[]) =>
    teamApi(`/api/cards/${encodeURIComponent(key)}/criteria`, { method: 'PUT', body }))
  const podeMarcar = pode(me, 'marcar_criterio') && !cancelado
  const podeEditar = pode(me, 'editar_criterios') && !cancelado

  function editar() {
    salvar.reset()
    setLinhas(lista.map((c, i) => ({ k: i, id: c.id, text: c.text })))
    setProx(lista.length)
  }
  const muda = (i: number, o: Partial<Linha>) => setLinhas((ls) => ls && ls.map((l, j) => (j === i ? { ...l, ...o } : l)))
  const troca = (i: number, j: number) => setLinhas((ls) => {
    if (!ls || j < 0 || j >= ls.length) return ls
    const out = [...ls]
    ;[out[i], out[j]] = [out[j], out[i]]
    return out
  })
  const enviar = () => {
    const body = (linhas ?? []).map((l) => ({ ...(l.id != null && { id: l.id }), text: l.text.trim() })).filter((l) => l.text !== '')
    salvar.mutate(body, { onSuccess: () => setLinhas(null) })
  }

  return (
    <section aria-label="Critérios de aceite" style={panel}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
        <h2 style={{ margin: 0, fontSize: 15 }}>Critérios de aceite</h2>
        <span style={{ ...sub, marginLeft: 'auto' }}>{`${feitos} de ${lista.length}`}</span>
      </div>
      {linhas ? (
        <>
          {linhas.map((l, i) => (
            <div key={l.k} style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
              <input aria-label={`Critério ${i + 1}`} style={input} maxLength={LIMITS.long} value={l.text} onChange={(e) => muda(i, { text: e.target.value })} />
              <button type="button" style={mini} aria-label={`Subir critério ${i + 1}`} disabled={i === 0} onClick={() => troca(i, i - 1)}>Subir</button>
              <button type="button" style={mini} aria-label={`Descer critério ${i + 1}`} disabled={i === linhas.length - 1} onClick={() => troca(i, i + 1)}>Descer</button>
              <button type="button" style={mini} aria-label={`Remover critério ${i + 1}`} onClick={() => setLinhas(linhas.filter((_, j) => j !== i))}>Remover</button>
            </div>
          ))}
          <button type="button" style={{ ...mini, alignSelf: 'flex-start' }}
            onClick={() => { setLinhas([...linhas, { k: prox, text: '' }]); setProx(prox + 1) }}>Acrescentar critério</button>
          <ErrorLine text={salvar.isError ? errText(salvar.error) : ''} />
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={salvar.isPending} onClick={enviar}>Salvar critérios</button>
            <button type="button" style={btn} disabled={salvar.isPending} onClick={() => { salvar.reset(); setLinhas(null) }}>Cancelar</button>
          </div>
        </>
      ) : (
        <>
          {lista.length === 0 && <p style={{ ...sub, margin: 0 }}>Sem critérios ainda.</p>}
          <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
            {lista.map((c) => (
              <li key={c.id} style={{ listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 2 }}>
                <label style={{ display: 'flex', gap: 8, alignItems: 'flex-start' }}>
                  <input type="checkbox" checked={!!c.checked_at} disabled={!podeMarcar || marcar.isPending}
                    onChange={() => marcar.mutate({ id: c.id, checked: !c.checked_at })} />
                  <span>{c.text}</span>
                </label>
                <span style={{ ...sub, marginLeft: 24, color: c.checked_at ? 'var(--text)' : 'var(--text-2)' }}>{nota(c, nomeDe)}</span>
              </li>
            ))}
          </ul>
          <ErrorLine text={marcar.isError ? errText(marcar.error) : ''} />
          {podeEditar && <button type="button" style={{ ...mini, alignSelf: 'flex-start' }} onClick={editar}>Editar critérios</button>}
        </>
      )}
    </section>
  )
}
