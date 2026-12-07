import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { patch } from '../../api/client'
import { useCards } from '../../api/queries'
import type { CardDetail, CardType, Priority } from '../../api/types'
import { PRIORITY_COLOR, PRIORITY_LABEL, TYPE_LABEL } from '../boardModel'
import { ErrorLine, btn, btnPrimary, input } from './shared'

const labelStyle: React.CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 5, fontSize: 11.5, fontWeight: 500, color: 'var(--text-2)',
}
const controlStyle: React.CSSProperties = {
  ...input, width: '100%', minHeight: 34, fontSize: 13, background: '#0F1116', border: '1px solid #262B36', borderRadius: 7,
}

// splitLabels: texto livre separado por vírgula ou espaço vira a lista de labels.
export const splitLabels = (s: string): string[] => s.split(/[,\s]+/).filter(Boolean)

// Hierarquia e classificação do card: tipo, épico, prioridade, labels e pontos.
// Envia só o que mudou (labels, quando mudam, vão como lista completa).
export function Hierarchy({ card }: { card: CardDetail }) {
  const qc = useQueryClient()
  const cards = useCards().data
  const type = card.type ?? 'tarefa'
  const priority = card.priority ?? 'media'
  const labels = (card.labels ?? []).join(', ')
  const points = card.points == null ? '' : String(card.points)
  const parent = card.parent_key ?? ''
  const [t, setT] = useState<CardType>(type)
  const [p, setP] = useState<Priority>(priority)
  const [epic, setEpic] = useState(parent)
  const [lab, setLab] = useState(labels)
  const [pts, setPts] = useState(points)

  const epics = (cards ?? []).filter((c) => c.type === 'epico' && c.column !== 'concluido' && c.key !== card.key)
  const hasParent = parent !== '' && epics.some((c) => c.key === parent)
  const dirty = t !== type || p !== priority || (t !== 'epico' && epic !== parent)
    || splitLabels(lab).join(' ') !== splitLabels(labels).join(' ') || pts.trim() !== points

  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, unknown> = {}
      if (t !== type) body.type = t
      if (p !== priority) body.priority = p
      if (t !== 'epico' && epic !== parent) body.parent_key = epic
      if (splitLabels(lab).join(' ') !== splitLabels(labels).join(' ')) body.labels = splitLabels(lab)
      if (pts.trim() !== points) {
        const n = Number(pts.trim().replace(',', '.'))
        if (pts.trim() !== '' && (!Number.isFinite(n) || n < 0)) throw new Error('points precisa ser um número maior ou igual a zero')
        body.points = pts.trim() === '' ? null : n
      }
      return patch(`/api/cards/${card.key}`, body)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['card', card.key] })
      qc.invalidateQueries({ queryKey: ['cards'] })
    },
  })

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 10 }}>
        <label style={labelStyle}>
          Tipo
          <select style={controlStyle} value={t} onChange={(e) => setT(e.target.value as CardType)}>
            {(Object.keys(TYPE_LABEL) as CardType[]).map((k) => <option key={k} value={k}>{TYPE_LABEL[k]}</option>)}
          </select>
        </label>
        <label style={labelStyle}>
          Prioridade
          <select style={{ ...controlStyle, color: PRIORITY_COLOR[p] }} value={p} onChange={(e) => setP(e.target.value as Priority)}>
            {(Object.keys(PRIORITY_LABEL) as Priority[]).map((k) => <option key={k} value={k}>{PRIORITY_LABEL[k]}</option>)}
          </select>
        </label>
        {t !== 'epico' && (
          <label style={{ ...labelStyle, gridColumn: '1 / -1' }}>
            Épico
            <select style={controlStyle} value={epic} onChange={(e) => setEpic(e.target.value)}>
              <option value="">sem épico</option>
              {parent !== '' && !hasParent && <option value={parent}>{parent} · {card.parent_title}</option>}
              {epics.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
            </select>
          </label>
        )}
        <label style={labelStyle}>
          Labels
          <input style={controlStyle} placeholder="api, urgente" value={lab} onChange={(e) => setLab(e.target.value)} />
        </label>
        <label style={labelStyle}>
          Pontos
          <input style={controlStyle} inputMode="decimal" placeholder="—" value={pts} onChange={(e) => setPts(e.target.value)} />
        </label>
      </div>
      <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
        <button
          type="button"
          style={dirty ? { ...btnPrimary, minHeight: 32, padding: '0 12px', fontSize: 12.5 } : { ...btn, minHeight: 32, padding: '0 12px', fontSize: 12.5 }}
          disabled={save.isPending}
          onClick={() => save.mutate()}
        >
          {save.isPending ? 'Salvando…' : 'Salvar classificação'}
        </button>
      </div>
      <ErrorLine error={save.error} />
    </div>
  )
}
