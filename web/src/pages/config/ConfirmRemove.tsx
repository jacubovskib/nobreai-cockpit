import { btn, btnPrimary } from '../card/shared'

// ConfirmRemove: o segundo passo do Remover dos cartões de conta (Claude e
// plataformas). O primeiro clique só abre esta pergunta; nada é apagado antes
// de "Confirmar remoção".
export function ConfirmRemove({ label, question, pending, onConfirm, onCancel }: {
  // label: o nome da conta no aria-label do grupo ("Confirmar remoção de …").
  label: string; question: string; pending: boolean; onConfirm(): void; onCancel(): void
}) {
  return (
    <div role="group" aria-label={`Confirmar remoção de ${label}`} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
      <span style={{ fontSize: 13 }}>{question}</span>
      <button type="button" style={btnPrimary} disabled={pending} onClick={onConfirm}>{pending ? 'Removendo…' : 'Confirmar remoção'}</button>
      <button type="button" style={btn} disabled={pending} onClick={onCancel}>Cancelar</button>
    </div>
  )
}
