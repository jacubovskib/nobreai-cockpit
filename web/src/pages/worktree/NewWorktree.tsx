import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post } from '../../api/client'
import { useCards } from '../../api/queries'
import type { Project } from '../../api/types'
import { useWithProject } from '../../app/project'
import { ErrorLine, btn, btnPrimary, input, panel } from '../card/shared'

const labelStyle: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 5, fontSize: 12, color: 'var(--text-2)',
}
const controlStyle: React.CSSProperties = {
  ...input, width: '100%', minHeight: 34, fontSize: 13, background: '#0F1116', border: '1px solid #262B36', borderRadius: 7,
}

export function NewWorktree({
  projects, defaultProjectId, onCreated,
}: {
  projects: Project[]; defaultProjectId: number | null; onCreated?: (msg: string) => void
}) {
  const withP = useWithProject()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const cardsQ = useCards()
  const cards = Array.isArray(cardsQ.data) ? cardsQ.data.filter((c) => c.column !== 'concluido' && c.type !== 'epico') : []
  const [open, setOpen] = useState(false)
  const [projectId, setProjectId] = useState<number>(defaultProjectId ?? projects[0]?.id ?? 0)
  const [branch, setBranch] = useState('')
  const [base, setBase] = useState('')
  const [cardKey, setCardKey] = useState('')
  const [openTerminal, setOpenTerminal] = useState(true)

  const effectiveProject = defaultProjectId ?? (projectId || projects[0]?.id || 0)

  const create = useMutation({
    mutationFn: async () => {
      const res = await post<{ project_id: number; path: string; branch: string }>('/api/worktrees', {
        project_id: effectiveProject,
        branch: branch.trim(),
        base: base.trim(),
        card_key: cardKey,
      })
      if (openTerminal) {
        try {
          const term = await post<{ id: string }>('/api/terminals', {
            dir: res.path,
            card_key: cardKey || undefined,
            resume_key: cardKey || undefined,
          })
          return { ...res, terminalId: term.id }
        } catch {
          return { ...res, terminalId: '' }
        }
      }
      return { ...res, terminalId: '' }
    },
    onSuccess: (res) => {
      setBranch('')
      setBase('')
      setCardKey('')
      setOpen(false)
      qc.invalidateQueries({ queryKey: ['worktrees'] })
      if (cardKey) qc.invalidateQueries({ queryKey: ['cards'] })
      if (res.terminalId) {
        navigate(withP(`/terminals?id=${encodeURIComponent(res.terminalId)}`))
      } else {
        onCreated?.(`Worktree criado em ${res.path} (${res.branch}).`)
      }
    },
  })

  if (projects.length === 0) return null

  if (!open) {
    return (
      <button type="button" style={btnPrimary} onClick={() => setOpen(true)}>
        + Novo worktree
      </button>
    )
  }

  return (
    <form
      aria-label="Novo worktree"
      onSubmit={(e) => {
        e.preventDefault()
        if (!branch.trim() || !effectiveProject) return
        create.mutate()
      }}
      style={{ ...panel, gap: 12, padding: 16, borderColor: '#323B50' }}
    >
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
        <strong style={{ fontSize: 14.5 }}>Novo worktree</strong>
        <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px', fontSize: 12 }} onClick={() => setOpen(false)}>Fechar</button>
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: 10 }}>
        {defaultProjectId == null && (
          <label style={labelStyle}>
            Projeto
            <select aria-label="Projeto do worktree" value={effectiveProject} onChange={(e) => setProjectId(Number(e.target.value))} style={controlStyle}>
              {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
          </label>
        )}
        <label style={labelStyle}>
          Branch
          <input
            aria-label="Nome da branch"
            className="mono"
            placeholder="feat/minha-entrega"
            value={branch}
            onChange={(e) => setBranch(e.target.value)}
            required
            style={controlStyle}
          />
        </label>
        <label style={labelStyle}>
          Branch base (opcional)
          <input
            aria-label="Branch base"
            className="mono"
            placeholder="padrão do projeto"
            value={base}
            onChange={(e) => setBase(e.target.value)}
            style={controlStyle}
          />
        </label>
        <label style={labelStyle}>
          Vincular a card (opcional)
          <select aria-label="Vincular a card" value={cardKey} onChange={(e) => setCardKey(e.target.value)} style={controlStyle}>
            <option value="">Nenhum</option>
            {cards.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
          </select>
        </label>
      </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 13, color: 'var(--text)', cursor: 'pointer' }}>
          <input type="checkbox" checked={openTerminal} onChange={(e) => setOpenTerminal(e.target.checked)} />
          Abrir terminal / agente ao criar
        </label>
        <div style={{ display: 'flex', gap: 8 }}>
          <button type="button" style={btn} onClick={() => setOpen(false)}>Cancelar</button>
          <button type="submit" style={btnPrimary} disabled={create.isPending || !branch.trim() || !effectiveProject}>
            {create.isPending ? 'Criando…' : 'Criar worktree'}
          </button>
        </div>
      </div>
      <ErrorLine error={create.error} />
    </form>
  )
}
