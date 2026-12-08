import { useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCards, useProjects } from '../api/queries'
import { post } from '../api/client'
import type { CardType, Priority } from '../api/types'
import { PRIORITY_LABEL, PRIORITY_ORDER, TYPE_LABEL } from './boardModel'
import { displayName, isGroup, projectOrChild, useProjectFilter } from '../app/project'
import { Dialog } from '../ui/Dialog'

const field: React.CSSProperties = { width: '100%', minHeight: 40, padding: '0 10px', borderRadius: 8, border: '1px solid #2E333E', background: 'var(--surface)', color: 'var(--text)', font: 'inherit' }
const area: React.CSSProperties = { ...field, padding: '8px 10px', resize: 'vertical' }
const btn: React.CSSProperties = { minHeight: 40, padding: '0 14px', borderRadius: 8, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const labelStyle: React.CSSProperties = { display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)', minWidth: 0 }
const row: React.CSSProperties = { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: 10 }

// NewTask: botão "Nova tarefa" que abre um diálogo e cria o card no Backlog.
// Com `epic`, o épico já vem escolhido (botão "Nova filha"); o projeto segue escolhível.
export function NewTask({ epic = '', label = 'Nova tarefa' }: { epic?: string; label?: string } = {}) {
  const [open, setOpen] = useState(false)
  const [title, setTitle] = useState('')
  const [goal, setGoal] = useState('')
  const [doneWhen, setDoneWhen] = useState('')
  const [assignee, setAssignee] = useState('')
  const [dueAt, setDueAt] = useState('')
  const [priority, setPriority] = useState<Priority>('media')
  const [project, setProject] = useState('')
  const [type, setType] = useState<CardType>('tarefa')
  const [parent, setParent] = useState(epic)
  const [error, setError] = useState('')
  // isPending só atualiza depois: a trava segura o segundo Enter ou clique.
  const sending = useRef(false)
  const qc = useQueryClient()
  const projects = useProjects().data
  const { projectId, visibleProjects, companyId } = useProjectFilter()
  const cards = useCards().data
  const scopedProjects = companyId === null ? (projects ?? []) : visibleProjects
  const scopedProjectIds = new Set(scopedProjects.map((p) => p.id))
  // Só épico pode ir para um grupo sem pasta.
  const choices = scopedProjects.filter((p) => type === 'epico' || !isGroup(p) || p.path !== '')
  // O épico da "Nova filha" entra sempre, mesmo concluído ou de outra empresa.
  const epics = (cards ?? []).filter((c) => c.type === 'epico' && (c.key === epic || (c.column !== 'concluido' && (companyId === null || scopedProjectIds.has(c.project_id)))))
  const receives = (id: number | null | undefined) => choices.find((p) => p.id === id)?.id
  // Épico que saiu da lista não é enviado. Sem a lista carregada não dá para saber: o servidor valida.
  const parentKey = type === 'epico' ? '' : !cards || epics.some((c) => c.key === parent) ? parent : ''
  const epicProject = epics.find((c) => c.key === parentKey)?.project_id
  // Épico de um grupo sem pasta: o sub-projeto do seletor global, senão o primeiro do grupo.
  const globalChild = choices.find((p) => p.id === projectId && p.parent_id === epicProject && epicProject !== undefined)?.id
  // A escolha à mão manda; depois o projeto do épico, o do seletor global e o primeiro.
  const chosen = receives(Number(project))
    ?? receives(epicProject)
    ?? globalChild
    ?? projectOrChild(choices, epicProject)
    ?? receives(projectId)
    ?? choices[0]?.id
  const create = useMutation({
    mutationFn: () =>
      post('/api/cards', {
        title: title.trim(), project_id: chosen, type,
        ...(parentKey ? { parent_key: parentKey } : {}),
        priority, assignee: assignee.trim(), due_at: dueAt, goal: goal.trim(), done_when: doneWhen.trim(),
      }),
    onSuccess: () => {
      setOpen(false); setTitle(''); setGoal(''); setDoneWhen(''); setAssignee(''); setDueAt('')
      setPriority('media'); setType('tarefa'); setParent(epic); setError('')
      qc.invalidateQueries({ queryKey: ['cards'] }); qc.invalidateQueries({ queryKey: ['overview'] })
      if (parentKey) qc.invalidateQueries({ queryKey: ['card', parentKey] })
    },
    onError: (e: Error) => setError(e.message),
    onSettled: () => { sending.current = false },
  })

  const close = () => { setOpen(false); setError('') }
  // Esc ou um clique fora não podem jogar fora o que foi digitado; só o Cancelar fecha.
  const dismiss = () => { if (![title, goal, doneWhen, assignee, dueAt].some((v) => v.trim())) close() }

  const form = (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (sending.current || !title.trim() || !chosen) return
        sending.current = true
        create.mutate()
      }}
      style={{ display: 'flex', flexDirection: 'column', gap: 10 }}
    >
      <label style={labelStyle}>
        Título
        <input value={title} onChange={(e) => setTitle(e.target.value)} style={field} />
      </label>
      <div style={row}>
        <label style={labelStyle}>
          Projeto
          <select value={chosen ?? ''} onChange={(e) => setProject(e.target.value)} style={field}>
            {choices.map((p) => <option key={p.id} value={p.id}>{displayName(p, projects ?? [])}</option>)}
          </select>
        </label>
        <label style={labelStyle}>
          Tipo
          <select value={type} onChange={(e) => setType(e.target.value as CardType)} style={field}>
            {(Object.keys(TYPE_LABEL) as CardType[]).map((k) => <option key={k} value={k}>{TYPE_LABEL[k]}</option>)}
          </select>
        </label>
        {type !== 'epico' && (
          <label style={labelStyle}>
            Épico
            <select value={parentKey} onChange={(e) => setParent(e.target.value)} style={field}>
              <option value="">sem épico</option>
              {epics.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
            </select>
          </label>
        )}
        <label style={labelStyle}>
          Prioridade
          <select value={priority} onChange={(e) => setPriority(e.target.value as Priority)} style={field}>
            {PRIORITY_ORDER.map((p) => <option key={p} value={p}>{PRIORITY_LABEL[p]}</option>)}
          </select>
        </label>
        <label style={labelStyle}>
          Pessoa (opcional)
          <input value={assignee} onChange={(e) => setAssignee(e.target.value)} style={field} />
        </label>
        <label style={labelStyle}>
          Prazo (opcional)
          <input type="date" value={dueAt} onChange={(e) => setDueAt(e.target.value)} style={field} />
        </label>
      </div>
      <label style={labelStyle}>
        Objetivo (opcional)
        <textarea rows={3} value={goal} onChange={(e) => setGoal(e.target.value)} style={area} />
      </label>
      <label style={labelStyle}>
        Pronto quando (opcional)
        <textarea rows={2} value={doneWhen} onChange={(e) => setDoneWhen(e.target.value)} style={area} />
      </label>
      {error && <span role="alert" style={{ color: 'var(--err)', fontSize: 13 }}>{error}</span>}
      <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
        <button type="button" style={btn} onClick={close}>Cancelar</button>
        <button type="submit" style={{ ...btn, background: '#2A2F3A', color: '#fff' }} disabled={create.isPending || !title.trim() || !chosen}>Criar tarefa</button>
      </div>
    </form>
  )

  return (
    <>
      <button type="button" onClick={() => setOpen(true)} style={{ ...btn, minHeight: 44, padding: '0 18px', border: 0, background: 'var(--text)', color: 'var(--bg)', fontWeight: 600 }}>
        {label}
      </button>
      {open && (
        <Dialog title={label} onClose={dismiss}>
          {projects && projects.length === 0 ? (
            <p style={{ margin: 0, fontSize: 13 }}>
              <Link to="/config">Cadastre um projeto em Configuração</Link>{' '}
              <button type="button" style={btn} onClick={close}>Fechar</button>
            </p>
          ) : form}
        </Dialog>
      )}
    </>
  )
}
