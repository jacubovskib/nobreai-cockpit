import { useEffect, useRef, useState } from 'react'
import { errText } from '../api'
import { useCloseSprint, type CloseChoice } from '../queries'
import type { Sprint, SprintBoardItem } from '../types'
import { ErrorLine, btn, btnPrimary, input, label, panel } from '../ui'

// Diálogo Encerrar (R6, D13): cada item não aceito vai para o próximo sprint (padrão) ou para o backlog.
export function CloseSprintDialog({ sprint, items, onClose }: { sprint: Sprint; items: SprintBoardItem[]; onClose: () => void }) {
  const abertos = items.filter((i) => i.state !== 'concluido')
  const [destino, setDestino] = useState<Record<string, CloseChoice>>(() => Object.fromEntries(abertos.map((i) => [i.key, 'next' as CloseChoice])))
  const encerrar = useCloseSprint()
  const primeiro = useRef<HTMLButtonElement>(null)
  useEffect(() => { primeiro.current?.focus() }, [])
  const titulo = `Encerrar ${sprint.name || `Sprint ${sprint.number}`}`
  // O mapa vai completo e sai dos itens abertos agora (o board pode ter mudado com
  // o diálogo aberto): mantém a escolha feita, item novo vai para o próximo sprint
  // e item que deixou de estar aberto sai do mapa.
  const enviar = () => {
    const items = Object.fromEntries(abertos.map((i) => [i.key, destino[i.key] ?? 'next'])) as Record<string, CloseChoice>
    encerrar.mutate({ id: sprint.id, items }, { onSuccess: onClose })
  }
  return (
    <div className="team-overlay" onKeyDown={(e) => { if (e.key === 'Escape' && !encerrar.isPending) onClose() }}>
      <div role="dialog" aria-modal="true" aria-labelledby="encerrar-titulo" style={{ ...panel, width: 'min(520px, 92vw)', maxHeight: '86vh', overflow: 'auto' }}>
        <h2 id="encerrar-titulo" style={{ margin: 0, fontSize: 16 }}>{titulo}</h2>
        {abertos.length === 0
          ? <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>Todas as histórias foram aceitas.</p>
          : <p style={{ margin: 0, fontSize: 13, color: 'var(--text-2)' }}>As histórias não aceitas vão para o próximo sprint. Escolha Backlog para devolver alguma.</p>}
        {abertos.map((i) => (
          <div key={i.key} style={{ display: 'grid', gridTemplateColumns: 'minmax(0, 1fr) 170px', gap: 10, alignItems: 'center' }}>
            <label style={{ ...label, fontSize: 13, color: 'var(--text)' }} htmlFor={`destino-${i.key}`}>
              <span className="mono" style={{ color: 'var(--text-2)', marginRight: 6 }}>{i.key}</span>{i.title}
            </label>
            <select id={`destino-${i.key}`} aria-label={`Destino de ${i.key}`} style={input} value={destino[i.key] ?? 'next'}
              onChange={(e) => setDestino({ ...destino, [i.key]: e.target.value as CloseChoice })}>
              <option value="next">Próximo sprint</option>
              <option value="backlog">Backlog</option>
            </select>
          </div>
        ))}
        <ErrorLine text={encerrar.isError ? errText(encerrar.error) : ''} />
        <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
          <button ref={primeiro} type="button" style={btn} disabled={encerrar.isPending} onClick={onClose}>Cancelar</button>
          <button type="button" style={btnPrimary} disabled={encerrar.isPending} onClick={enviar}>Encerrar</button>
        </div>
      </div>
    </div>
  )
}
