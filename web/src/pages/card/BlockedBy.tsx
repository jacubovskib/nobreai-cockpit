import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { patch } from '../../api/client'
import type { Card } from '../../api/types'
import { ErrorLine, btn, btnPrimary, input } from './shared'

// Bloqueado por: chave do card que precisa terminar antes (vazio limpa).
export function BlockedBy({ card }: { card: Card }) {
  const qc = useQueryClient()
  const [v, setV] = useState(card.blocked_by ?? '')
  const dirty = v.trim() !== (card.blocked_by ?? '')
  const save = useMutation({
    mutationFn: () => patch(`/api/cards/${card.key}`, { blocked_by: v.trim() }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['card', card.key] })
      qc.invalidateQueries({ queryKey: ['cards'] })
    },
  })
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <label htmlFor={`blocked-by-${card.key}`} style={{ fontSize: 11.5, fontWeight: 500, color: 'var(--text-2)' }}>
        Bloqueado por
      </label>
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <input
          id={`blocked-by-${card.key}`}
          style={{ ...input, flex: 1, minWidth: 0, minHeight: 34, fontSize: 13, background: '#0F1116', border: '1px solid #262B36', borderRadius: 7 }}
          className="mono"
          placeholder="NAC-4"
          value={v}
          onChange={(e) => setV(e.target.value)}
        />
        <button
          type="button"
          style={dirty ? { ...btnPrimary, minHeight: 34, padding: '0 10px', fontSize: 12.5, flexShrink: 0 } : { ...btn, minHeight: 34, padding: '0 10px', fontSize: 12.5, flexShrink: 0 }}
          disabled={save.isPending}
          onClick={() => save.mutate()}
        >
          Salvar bloqueio
        </button>
      </div>
      <ErrorLine error={save.error} />
    </div>
  )
}
