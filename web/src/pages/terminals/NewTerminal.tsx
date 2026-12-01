import { useEffect, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { ApiError } from '../../api/client'
import { useAgents } from '../../api/queries'
import type { Card, Project } from '../../api/types'
import { agentInfo } from '../../ui/agents'
import { OTHER, cardsForProject, createTerminal } from './newTerminalModel'

export interface NewTerminalProps {
  projects: Project[]
  cards: Card[]
  defaultProjectId: number | null // projeto da aba atual; null em "Todos"
  onCreated(terminalId: string): void
  onClose(): void
}

const overlay: React.CSSProperties = {
  position: 'fixed', inset: 0, zIndex: 50, background: 'rgba(0,0,0,.5)', display: 'flex', justifyContent: 'center', alignItems: 'flex-start', paddingTop: '12vh',
}
const box: React.CSSProperties = {
  width: 'min(480px, calc(100vw - 32px))', maxHeight: '76vh', overflowY: 'auto', background: 'var(--surface, #1B1F27)',
  border: '1px solid #3A404D', borderRadius: 12, padding: 16, display: 'flex', flexDirection: 'column', gap: 12,
}
const field: React.CSSProperties = { display: 'flex', flexDirection: 'column', gap: 4, color: 'var(--text-2)', fontSize: 13 }
const control: React.CSSProperties = { minHeight: 32, borderRadius: 8, border: '1px solid #3A404D', background: '#14171D', color: 'var(--text)', padding: '4px 8px', font: 'inherit' }
const btn: React.CSSProperties = { minHeight: 32, padding: '4px 14px', borderRadius: 8, border: '1px solid #3A404D', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const primary: React.CSSProperties = { ...btn, background: 'var(--accent, #3987E5)', borderColor: 'transparent', color: '#fff' }

export function NewTerminal({ projects, cards, defaultProjectId, onCreated, onClose }: NewTerminalProps) {
  const agentsQ = useAgents()
  // Erro ou formato inesperado em /api/agents vale como lista vazia.
  const agents = Array.isArray(agentsQ.data) ? agentsQ.data : []
  const installed = agents.filter((a) => a.detection.found)

  const [project, setProject] = useState<string>(() => {
    if (defaultProjectId !== null && projects.some((p) => p.id === defaultProjectId)) return String(defaultProjectId)
    return projects.length > 0 ? String(projects[0].id) : OTHER
  })
  const [picked, setPicked] = useState('')
  const [cardKey, setCardKey] = useState('')
  const [path, setPath] = useState('')
  const agent = installed.some((a) => a.agent === picked) ? picked : installed[0]?.agent ?? ''

  const other = project === OTHER
  const proj = other ? undefined : projects.find((p) => String(p.id) === project)
  const options = proj ? cardsForProject(cards, projects, proj.id) : []
  const dir = other ? path.trim() : proj?.path ?? ''
  const card = !other && options.some((c) => c.key === cardKey) ? cardKey : ''
  const valid = agent !== '' && dir.startsWith('/')

  const start = useMutation({
    mutationFn: (force: boolean) => createTerminal({ agent, dir, cardKey: card, force }),
    onSuccess: (id) => onCreated(id),
  })
  const err = start.error
  const conflict = err instanceof ApiError && err.status === 409

  // Esc na janela, como na Palette: clicar no vazio manda o foco ao body e
  // a tecla segue valendo. O ref evita reassinar a cada render.
  const onKey = useRef<(e: KeyboardEvent) => void>(() => {})
  onKey.current = (e) => {
    if (e.isComposing) return
    if (e.key === 'Escape') { e.preventDefault(); onClose() }
  }
  useEffect(() => {
    const h = (e: KeyboardEvent) => onKey.current(e)
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [])

  return (
    <div style={overlay} onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div role="dialog" aria-modal="true" aria-label="Novo terminal" style={box}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Novo terminal</h2>
        <label style={field}>
          Projeto
          <select style={control} value={project} onChange={(e) => { setProject(e.target.value); setCardKey('') }}>
            {projects.map((p) => <option key={p.id} value={String(p.id)}>{p.name}</option>)}
            <option value={OTHER}>Outra pasta…</option>
          </select>
        </label>
        {other && (
          <label style={field}>
            Caminho da pasta
            <input style={control} value={path} placeholder="/caminho/absoluto" onChange={(e) => setPath(e.target.value)} />
          </label>
        )}
        <label style={field}>
          Agente
          <select style={control} value={agent} onChange={(e) => setPicked(e.target.value)}>
            {agents.map((a) => (
              <option key={a.agent} value={a.agent} disabled={!a.detection.found}>
                {agentInfo(a.agent).name}{a.detection.found ? '' : ' (não instalado)'}
              </option>
            ))}
          </select>
        </label>
        {!agentsQ.isPending && installed.length === 0 && <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Nenhum agente instalado.</p>}
        {!other && (
          <label style={field}>
            Card
            <select style={control} value={card} onChange={(e) => setCardKey(e.target.value)}>
              <option value="">Nenhum</option>
              {options.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
            </select>
          </label>
        )}
        {err != null && (
          <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>{err instanceof Error ? err.message : 'erro inesperado'}</p>
        )}
        {conflict && (
          <div>
            <button type="button" style={btn} disabled={start.isPending} onClick={() => start.mutate(true)}>Forçar mesmo assim</button>
          </div>
        )}
        <div style={{ display: 'flex', gap: 10, justifyContent: 'flex-end' }}>
          <button type="button" style={btn} onClick={onClose}>Cancelar</button>
          <button type="button" style={{ ...primary, opacity: valid && !start.isPending ? 1 : 0.5 }} disabled={!valid || start.isPending} onClick={() => start.mutate(false)}>Criar terminal</button>
        </div>
      </div>
    </div>
  )
}
