import { useState } from 'react'
import { useParams } from 'react-router-dom'
import { errText, teamApi } from '../api'
import { useMe, useMembers, useSettings, useStory, useStoryMutation } from '../queries'
import { Actions } from '../story/Actions'
import { Activity } from '../story/Activity'
import { Criteria } from '../story/Criteria'
import { Header } from '../story/Header'
import { Questions } from '../story/Questions'
import { Side } from '../story/Side'
import { LIMITS, type Card } from '../types'
import { ErrorLine, btn, btnPrimary, input, label, panel, pode } from '../ui'

// "Como X, quero Y, para Z": o X em negrito; fora desse formato, o texto como veio.
function ComoX({ texto }: { texto: string }) {
  const m = /^(como)\s+([^,]+?)(\s*,[\s\S]*)$/i.exec(texto)
  if (!m) return <>{texto}</>
  return <>{m[1]} <strong>{m[2]}</strong>{m[3]}</>
}

// Objetivo do item, editável com editar_backlog.
function Objetivo({ item, editavel }: { item: Card; editavel: boolean }) {
  const [rascunho, setRascunho] = useState<string | null>(null)
  const salvar = useStoryMutation(item.key, (goal: string) =>
    teamApi(`/api/cards/${encodeURIComponent(item.key)}`, { method: 'PATCH', body: { goal } }))
  const goal = item.goal.value
  return (
    <section aria-label="História" style={panel}>
      <h2 style={{ margin: 0, fontSize: 15 }}>História</h2>
      {rascunho == null ? (
        <>
          <p style={{ margin: 0, whiteSpace: 'pre-wrap' }}>{goal ? <ComoX texto={goal} /> : <span style={{ color: 'var(--text-2)' }}>Sem objetivo ainda.</span>}</p>
          {editavel && (
            <button type="button" style={{ ...btn, alignSelf: 'flex-start', minHeight: 30 }} onClick={() => { salvar.reset(); setRascunho(goal) }}>Editar objetivo</button>
          )}
        </>
      ) : (
        <>
          <label style={label} htmlFor="story-objetivo">Objetivo</label>
          <textarea id="story-objetivo" style={{ ...input, minHeight: 90 }} maxLength={LIMITS.long} value={rascunho} onChange={(e) => setRascunho(e.target.value)} />
          <ErrorLine text={salvar.isError ? errText(salvar.error) : ''} />
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} disabled={salvar.isPending || rascunho === goal}
              onClick={() => salvar.mutate(rascunho, { onSuccess: () => setRascunho(null) })}>Salvar objetivo</button>
            <button type="button" style={btn} disabled={salvar.isPending} onClick={() => setRascunho(null)}>Cancelar</button>
          </div>
        </>
      )}
    </section>
  )
}

// Página da história (/historia/:key): cabeçalho, ações, a coluna principal
// (objetivo, critérios, perguntas e atividade) e a coluna lateral.
export function Story() {
  const { key = '' } = useParams()
  const q = useStory(key)
  const me = useMe().data
  const membros = useMembers().data ?? []
  const settings = useSettings()
  if (q.isPending) return <p className="placeholder">Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  const s = q.data
  const nomeDe = (id: number) => membros.find((m) => m.id === id)?.name ?? `membro ${id}`
  const cancelado = !!s.item.canceled_at
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <Header s={s} me={me} membros={membros} poId={settings.data?.po_member_id} tz={settings.data?.timezone} />
      <Actions s={s} me={me} />
      <div className="team-story">
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
          <Objetivo item={s.item} editavel={!cancelado && pode(me, 'editar_backlog')} />
          <Criteria s={s} me={me} nomeDe={nomeDe} />
          <Questions s={s} membros={membros} poId={settings.data?.po_member_id} tz={settings.data?.timezone} />
          <Activity s={s} membros={membros} tz={settings.data?.timezone} />
        </div>
        <aside aria-label="Lateral da história" style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
          <Side s={s} membros={membros} />
        </aside>
      </div>
    </div>
  )
}
