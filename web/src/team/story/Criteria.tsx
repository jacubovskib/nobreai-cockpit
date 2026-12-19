import { useState } from 'react'
import { errText, teamApi } from '../api'
import { useStoryMutation } from '../queries'
import { LIMITS, type Criterion, type Me, type StoryView } from '../types'
import { Badge, Button, ErrorLine, Panel, pode } from '../ui'
import '../styles/story.css'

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
  // Edição com mudança ainda não salva (texto, ordem, novos ou removidos): segura a gaveta (veja Modal).
  const mudou = !!linhas && (linhas.length !== lista.length || linhas.some((l, i) => l.id !== lista[i].id || l.text !== lista[i].text))
  const enviar = () => {
    const body = (linhas ?? []).map((l) => ({ ...(l.id != null && { id: l.id }), text: l.text.trim() })).filter((l) => l.text !== '')
    salvar.mutate(body, { onSuccess: () => setLinhas(null) })
  }

  return (
    <Panel aria-label="Critérios de aceite" title="Critérios de aceite"
      actions={<Badge tone={lista.length > 0 && feitos === lista.length ? 'ok' : 'neutral'}>{`${feitos} de ${lista.length}`}</Badge>}>
      {linhas ? (
        <>
          {linhas.map((l, i) => (
            <div key={l.k} className="team-criterion-edit">
              <input aria-label={`Critério ${i + 1}`} className="team-input" maxLength={LIMITS.long} value={l.text} onChange={(e) => muda(i, { text: e.target.value })} />
              <Button size="sm" aria-label={`Subir critério ${i + 1}`} disabled={i === 0} onClick={() => troca(i, i - 1)}>Subir</Button>
              <Button size="sm" aria-label={`Descer critério ${i + 1}`} disabled={i === linhas.length - 1} onClick={() => troca(i, i + 1)}>Descer</Button>
              <Button size="sm" aria-label={`Remover critério ${i + 1}`} onClick={() => setLinhas(linhas.filter((_, j) => j !== i))}>Remover</Button>
            </div>
          ))}
          <Button size="sm" className="team-self-start"
            onClick={() => { setLinhas([...linhas, { k: prox, text: '' }]); setProx(prox + 1) }}>Acrescentar critério</Button>
          <ErrorLine text={salvar.isError ? errText(salvar.error) : ''} />
          <div className="team-actions" data-unsaved={mudou || undefined}>
            <Button variant="primary" disabled={salvar.isPending} onClick={enviar}>Salvar critérios</Button>
            <Button disabled={salvar.isPending} onClick={() => { salvar.reset(); setLinhas(null) }}>Cancelar</Button>
          </div>
        </>
      ) : (
        <>
          {lista.length === 0 && <p className="team-note">Sem critérios ainda.</p>}
          <ul className="team-criteria">
            {lista.map((c) => (
              <li key={c.id} className={c.checked_at ? 'team-criterion team-criterion-done' : 'team-criterion'}>
                <label className="team-criterion-label">
                  <input type="checkbox" className="team-criterion-check" checked={!!c.checked_at} disabled={!podeMarcar || marcar.isPending}
                    onChange={() => marcar.mutate({ id: c.id, checked: !c.checked_at })} />
                  <span>{c.text}</span>
                </label>
                <span className="team-criterion-note">{nota(c, nomeDe)}</span>
              </li>
            ))}
          </ul>
          <ErrorLine text={marcar.isError ? errText(marcar.error) : ''} />
          {podeEditar && <Button size="sm" className="team-self-start" onClick={editar}>Editar critérios</Button>}
        </>
      )}
    </Panel>
  )
}
