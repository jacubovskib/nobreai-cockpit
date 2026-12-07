import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCards, useProjects } from '../api/queries'
import { post } from '../api/client'
import type { CardType } from '../api/types'
import { TYPE_LABEL } from './boardModel'
import { displayName, isGroup, useProjectFilter } from '../app/project'

const field: React.CSSProperties = { minHeight: 40, padding: '0 10px', borderRadius: 8, border: '1px solid #2E333E', background: 'var(--surface)', color: 'var(--text)', font: 'inherit' }
const btn: React.CSSProperties = { minHeight: 40, padding: '0 14px', borderRadius: 8, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }

// NewTask: botão "Nova tarefa" que abre um formulário inline e cria o card no Backlog.
// Com `epic`, o épico já vem escolhido (botão "Nova filha"); o projeto segue escolhível.
export function NewTask({ epic = '', label = 'Nova tarefa' }: { epic?: string; label?: string } = {}) {
  const [open, setOpen] = useState(false)
  const [title, setTitle] = useState('')
  const [goal, setGoal] = useState('')
  const [project, setProject] = useState('')
  const [type, setType] = useState<CardType>('tarefa')
  const [parent, setParent] = useState(epic)
  const [error, setError] = useState('')
  const qc = useQueryClient()
  const projects = useProjects().data
  const { projectId, visibleProjects, companyId } = useProjectFilter()
  const cards = useCards().data
  const scopedProjects = companyId === null ? (projects ?? []) : visibleProjects
  const scopedProjectIds = new Set(scopedProjects.map((p) => p.id))
  // Só épico pode ir para um grupo sem pasta.
  const choices = scopedProjects.filter((p) => type === 'epico' || !isGroup(p) || p.path !== '')
  const repos = choices
  const epics = (cards ?? []).filter((c) => c.type === 'epico' && (c.column !== 'concluido' || c.key === epic) && (companyId === null || scopedProjectIds.has(c.project_id)))
  const chosen = project || String(repos.find((p) => p.id === projectId)?.id ?? repos[0]?.id ?? '')
  const create = useMutation({
    mutationFn: () =>
      post('/api/cards', {
        title: title.trim(), goal: goal.trim(), project_id: Number(chosen), type,
        ...(type !== 'epico' && parent ? { parent_key: parent } : {}),
      }),
    onSuccess: () => {
      setOpen(false); setTitle(''); setGoal(''); setType('tarefa'); setParent(epic); setError('')
      qc.invalidateQueries({ queryKey: ['cards'] }); qc.invalidateQueries({ queryKey: ['overview'] })
      if (epic) qc.invalidateQueries({ queryKey: ['card', epic] })
    },
    onError: (e: Error) => setError(e.message),
  })

  if (!open) {
    return (
      <button type="button" onClick={() => setOpen(true)} style={{ ...btn, minHeight: 44, padding: '0 18px', border: 0, background: 'var(--text)', color: 'var(--bg)', fontWeight: 600 }}>
        {label}
      </button>
    )
  }
  if (projects && projects.length === 0) {
    return (
      <p style={{ margin: 0, fontSize: 13 }}>
        <Link to="/config">Cadastre um projeto em Configuração</Link>{' '}
        <button type="button" style={btn} onClick={() => setOpen(false)}>Fechar</button>
      </p>
    )
  }
  return (
    <form
      onSubmit={(e) => { e.preventDefault(); if (title.trim() && projects?.length) create.mutate() }}
      style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'flex-end' }}
    >
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }}>
        Título
        <input value={title} onChange={(e) => setTitle(e.target.value)} style={field} />
      </label>
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }}>
        Objetivo (opcional)
        <input value={goal} onChange={(e) => setGoal(e.target.value)} style={field} />
      </label>
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }}>
        Projeto
        <select value={chosen} onChange={(e) => setProject(e.target.value)} style={field}>
          {choices.map((p) => <option key={p.id} value={p.id}>{displayName(p, projects ?? [])}</option>)}
        </select>
      </label>
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }}>
        Tipo
        <select value={type} onChange={(e) => setType(e.target.value as CardType)} style={field}>
          {(Object.keys(TYPE_LABEL) as CardType[]).map((k) => <option key={k} value={k}>{TYPE_LABEL[k]}</option>)}
        </select>
      </label>
      {type !== 'epico' && (
        <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12, color: 'var(--text-2)' }}>
          Épico
          <select value={parent} onChange={(e) => setParent(e.target.value)} style={field}>
            <option value="">sem épico</option>
            {epics.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
          </select>
        </label>
      )}
      <button type="submit" style={{ ...btn, background: '#2A2F3A', color: '#fff' }} disabled={create.isPending || !title.trim()}>Criar tarefa</button>
      <button type="button" style={btn} onClick={() => { setOpen(false); setError('') }}>Cancelar</button>
      {error && <span role="alert" style={{ color: 'var(--err)', fontSize: 13, flexBasis: '100%' }}>{error}</span>}
    </form>
  )
}
