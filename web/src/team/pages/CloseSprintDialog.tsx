import { useState } from 'react'
import { errText } from '../api'
import { useCloseSprint, type CloseChoice } from '../queries'
import type { Sprint, SprintBoardItem } from '../types'
import { Button, ErrorLine, Modal } from '../ui'
import '../styles/story.css'

// Diálogo Encerrar (R6, D13): cada item não aceito vai para o próximo sprint (padrão) ou para o backlog.
export function CloseSprintDialog({ sprint, items, onClose }: { sprint: Sprint; items: SprintBoardItem[]; onClose: () => void }) {
  const abertos = items.filter((i) => i.state !== 'concluido')
  const [destino, setDestino] = useState<Record<string, CloseChoice>>(() => Object.fromEntries(abertos.map((i) => [i.key, 'next' as CloseChoice])))
  const encerrar = useCloseSprint()
  const titulo = `Encerrar ${sprint.name || `Sprint ${sprint.number}`}`
  // O mapa vai completo e sai dos itens abertos agora (o board pode ter mudado com
  // o diálogo aberto): mantém a escolha feita, item novo vai para o próximo sprint
  // e item que deixou de estar aberto sai do mapa.
  const enviar = () => {
    const items = Object.fromEntries(abertos.map((i) => [i.key, destino[i.key] ?? 'next'])) as Record<string, CloseChoice>
    encerrar.mutate({ id: sprint.id, items }, { onSuccess: onClose })
  }
  return (
    <Modal label={titulo} onClose={onClose} canClose={!encerrar.isPending} className="team-dialog">
      <h2 className="team-dialog-title">{titulo}</h2>
      <p className="team-note">
        {abertos.length === 0 ? 'Todas as histórias foram aceitas.' : 'As histórias não aceitas vão para o próximo sprint. Escolha Backlog para devolver alguma.'}
      </p>
      {abertos.length > 0 && (
        <div className="team-close-list">
          {abertos.map((i) => (
            <div key={i.key} className="team-close-row">
              <label className="team-close-label" htmlFor={`destino-${i.key}`}>
                <span className="team-mono team-muted">{i.key}</span> {i.title}
              </label>
              <select id={`destino-${i.key}`} aria-label={`Destino de ${i.key}`} className="team-input" value={destino[i.key] ?? 'next'}
                onChange={(e) => setDestino({ ...destino, [i.key]: e.target.value as CloseChoice })}>
                <option value="next">Próximo sprint</option>
                <option value="backlog">Backlog</option>
              </select>
            </div>
          ))}
        </div>
      )}
      <ErrorLine text={encerrar.isError ? errText(encerrar.error) : ''} />
      <div className="team-dialog-foot">
        {/* O foco começa em Cancelar, não no primeiro seletor. */}
        <Button data-autofocus disabled={encerrar.isPending} onClick={onClose}>Cancelar</Button>
        <Button variant="primary" disabled={encerrar.isPending} onClick={enviar}>Encerrar</Button>
      </div>
    </Modal>
  )
}
