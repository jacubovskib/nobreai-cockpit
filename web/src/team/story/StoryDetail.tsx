import { useState } from 'react'
import { errText, teamApi } from '../api'
import { useMe, useMembers, useSettings, useStory, useStoryMutation } from '../queries'
import { LIMITS, type Card } from '../types'
import { Button, ErrorLine, Panel, pode } from '../ui'
import { Actions } from './Actions'
import { Activity } from './Activity'
import { Criteria } from './Criteria'
import { Header } from './Header'
import { Questions } from './Questions'
import { Side } from './Side'
import '../styles/story.css'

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
    <Panel aria-label="História" title="História">
      {rascunho == null ? (
        <>
          <p className="team-story-goal">{goal ? <ComoX texto={goal} /> : <span className="team-muted">Sem objetivo ainda.</span>}</p>
          {editavel && (
            <Button size="sm" className="team-self-start" onClick={() => { salvar.reset(); setRascunho(goal) }}>Editar objetivo</Button>
          )}
        </>
      ) : (
        <>
          <label className="team-field-label" htmlFor="story-objetivo">Objetivo</label>
          <textarea id="story-objetivo" className="team-input team-story-goal-edit" maxLength={LIMITS.long} value={rascunho} data-unsaved={rascunho !== goal || undefined} onChange={(e) => setRascunho(e.target.value)} />
          <ErrorLine text={salvar.isError ? errText(salvar.error) : ''} />
          <div className="team-actions">
            <Button variant="primary" disabled={salvar.isPending || rascunho === goal}
              onClick={() => salvar.mutate(rascunho, { onSuccess: () => setRascunho(null) })}>Salvar objetivo</Button>
            <Button disabled={salvar.isPending} onClick={() => setRascunho(null)}>Cancelar</Button>
          </div>
        </>
      )}
    </Panel>
  )
}

// Detalhe da história, o mesmo na página (/historia/:key) e na gaveta do Sprint:
// cabeçalho com a faixa de metadados, ações, coluna principal (objetivo, critérios,
// perguntas e atividade) e lateral (implementação, levar para um agente, esforço).
// naGaveta: uma coluna só, sem trilha e com o título em h2.
export function StoryDetail({ storyKey, naGaveta = false }: { storyKey: string; naGaveta?: boolean }) {
  const q = useStory(storyKey)
  const me = useMe().data
  const membros = useMembers().data ?? []
  const settings = useSettings()
  if (q.isPending) return <p className="team-loading">Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  const s = q.data
  const nomeDe = (id: number) => membros.find((m) => m.id === id)?.name ?? `membro ${id}`
  const cancelado = !!s.item.canceled_at
  const tz = settings.data?.timezone
  const poId = settings.data?.po_member_id
  return (
    <div className={naGaveta ? 'team-story-detail team-story-detail-drawer' : 'team-story-detail'}>
      <Header s={s} me={me} membros={membros} poId={poId} tz={tz} naGaveta={naGaveta} />
      <Actions s={s} me={me} />
      <div className="team-story-grid">
        <div className="team-story-col">
          <Objetivo item={s.item} editavel={!cancelado && pode(me, 'editar_backlog')} />
          <Criteria s={s} me={me} nomeDe={nomeDe} />
          <Questions s={s} membros={membros} poId={poId} tz={tz} />
          <Activity s={s} membros={membros} tz={tz} />
        </div>
        <aside aria-label="Lateral da história" className="team-story-col">
          <Side s={s} membros={membros} />
        </aside>
      </div>
    </div>
  )
}
