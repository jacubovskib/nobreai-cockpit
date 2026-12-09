import { useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { useMutation } from '@tanstack/react-query'
import { post } from '../../api/client'
import type { CardType, Priority, Project } from '../../api/types'
import { displayName, isGroup, projectOrChild } from '../../app/project'
import { TYPE_LABEL } from '../boardModel'
import { actionPrimary, selectStyle, smallBtn } from './styles'

const TYPES = Object.keys(TYPE_LABEL) as CardType[]
const compact: CSSProperties = { ...selectStyle, minHeight: 30, fontSize: 12 }

// InlineCreate: o "+ Criar" do Backlog. `defaultProjectId`, `defaultEpic` e
// `defaultPriority` vêm do filtro ou da raia onde o botão está.
export function InlineCreate({
  projects, defaultProjectId, epics, defaultEpic, defaultPriority, laneLabel, onCreated,
}: {
  projects: Project[]; defaultProjectId: number | null
  epics: { key: string; title: string; project_id: number }[]
  defaultEpic: string; defaultPriority?: Priority; laneLabel?: string; onCreated: () => void
}) {
  const [open, setOpen] = useState(false)
  const [title, setTitle] = useState('')
  const [type, setType] = useState<CardType>('tarefa')
  // null = ainda não escolhido à mão: segue o padrão.
  const [pickedProject, setPickedProject] = useState<number | null>(null)
  const [pickedEpic, setPickedEpic] = useState<string | null>(null)
  const [error, setError] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  // isPending só atualiza depois: a trava segura o segundo Enter ou clique.
  const sending = useRef(false)

  const forgetPicks = () => { setPickedProject(null); setPickedEpic(null) }
  // Filtro ou raia mudou: as escolhas à mão valiam para o padrão antigo. O título fica.
  const defaults = `${defaultProjectId}|${defaultEpic}`
  const [seenDefaults, setSeenDefaults] = useState(defaults)
  if (seenDefaults !== defaults) {
    setSeenDefaults(defaults)
    forgetPicks()
  }

  // Só épico pode ir para um grupo sem pasta.
  const choices = projects.filter((p) => type === 'epico' || !isGroup(p) || p.path !== '')
  const receives = (id: number | null | undefined) => choices.find((p) => p.id === id)?.id
  // Épico que não está na lista não é enviado sem aparecer no seletor.
  const epic = type === 'epico' ? undefined : epics.find((e) => e.key === (pickedEpic ?? defaultEpic))
  const fixed = receives(defaultProjectId)
  // Filtro ou raia num grupo sem pasta: o sub-projeto do épico, senão o primeiro.
  const epicChild = choices.find((p) => defaultProjectId !== null && p.parent_id === defaultProjectId && p.id === epic?.project_id)?.id
  const project = fixed
    ?? receives(pickedProject)
    ?? epicChild
    ?? projectOrChild(choices, defaultProjectId)
    ?? projectOrChild(choices, epic?.project_id)
    ?? choices[0]?.id

  const create = useMutation({
    mutationFn: () => post('/api/cards', {
      title: title.trim(), type, project_id: project,
      ...(epic ? { parent_key: epic.key } : {}),
      ...(defaultPriority ? { priority: defaultPriority } : {}),
    }),
    onSuccess: () => {
      setTitle('')
      setType('tarefa')
      forgetPicks()
      setError('')
      setOpen(false)
      onCreated()
    },
    onError: (e: Error) => setError(e.message),
    onSettled: () => { sending.current = false },
  })

  const close = () => { setOpen(false); setType('tarefa'); setError(''); forgetPicks() }

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => {
          setOpen(true)
          setTimeout(() => inputRef.current?.focus(), 0)
        }}
        style={{
          display: 'flex', alignItems: 'center', gap: 6, width: '100%', minHeight: 34, padding: '4px 10px',
          borderRadius: 8, border: '1px dashed #2E333E', background: 'transparent', color: 'var(--text-2)',
          font: 'inherit', fontSize: 12.5, cursor: 'pointer', textAlign: 'left',
        }}
      >
        {laneLabel ? `+ Criar em ${laneLabel}` : '+ Criar'}
      </button>
    )
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (sending.current || !title.trim() || !project) return
        sending.current = true
        create.mutate()
      }}
      style={{
        display: 'flex', flexDirection: 'column', gap: 8, padding: 10, borderRadius: 9,
        background: '#181B22', border: '1px solid #3A3F4B',
      }}
    >
      <input
        ref={inputRef}
        aria-label="Título do novo card"
        placeholder="O que precisa ser feito?"
        value={title}
        onChange={(e) => setTitle(e.target.value)}
        onKeyDown={(e) => { if (e.key === 'Escape') close() }}
        style={{ ...selectStyle, width: '100%', padding: '0 10px', background: '#0F1116' }}
      />
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
        <select aria-label="Tipo do novo card" value={type} onChange={(e) => setType(e.target.value as CardType)} style={compact}>
          {TYPES.map((t) => <option key={t} value={t}>{TYPE_LABEL[t]}</option>)}
        </select>
        {type !== 'epico' && (
          <select aria-label="Épico do novo card" value={epic?.key ?? ''} onChange={(e) => setPickedEpic(e.target.value)} style={{ ...compact, flex: 1, minWidth: 90 }}>
            <option value="">sem épico</option>
            {epics.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
          </select>
        )}
        {fixed === undefined && projects.length > 1 && (
          <select aria-label="Projeto do novo card" value={project ?? ''} onChange={(e) => setPickedProject(Number(e.target.value))} style={{ ...compact, flex: 1, minWidth: 90 }}>
            {choices.map((p) => <option key={p.id} value={p.id}>{displayName(p, projects)}</option>)}
          </select>
        )}
      </div>
      {error && <span role="alert" style={{ fontSize: 12, color: 'var(--err)' }}>{error}</span>}
      <div style={{ display: 'flex', gap: 6, justifyContent: 'flex-end' }}>
        <button type="button" style={smallBtn} onClick={close}>Cancelar</button>
        <button type="submit" disabled={create.isPending || !title.trim() || !project} style={{ ...actionPrimary, minHeight: 28, padding: '0 10px', cursor: 'pointer' }}>
          {create.isPending ? 'Criando…' : 'Criar'}
        </button>
      </div>
    </form>
  )
}
