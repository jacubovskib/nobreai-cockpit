import { useRef, useState } from 'react'
import { removeTerminal } from '../../api/terminals'
import { dropDraft } from './inputDrafts'

export interface CloseState {
  confirming: boolean; busy: boolean; error: string
  request(): void; confirm(): void; cancel(): void
}

// Fechar = encerrar o agente (se vivo) e tirar o terminal da lista.
// Vivo pede confirmação; encerrado fecha direto. Falha deixa o terminal onde está.
// onBusy acompanha o pedido do começo ao fim, mesmo que quem pediu desmonte antes.
// onError avisa a falha (a lista pode estar velha: o terminal expirou).
export function useCloseTerminal(a: { id: string; live: boolean; onClosed(): void; onBusy?(busy: boolean): void; onError?(message: string): void }): CloseState {
  const [confirming, setConfirming] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const inFlight = useRef(false)

  const run = async () => {
    if (inFlight.current) return
    inFlight.current = true
    setBusy(true); setError('')
    a.onBusy?.(true)
    try {
      await removeTerminal(a.id)
      setConfirming(false)
      dropDraft(a.id)
      a.onClosed()
    } catch (e) {
      const msg = e instanceof Error ? e.message : 'não foi possível fechar o terminal'
      setError(msg)
      a.onError?.(msg)
    } finally {
      inFlight.current = false
      setBusy(false)
      a.onBusy?.(false)
    }
  }

  return {
    confirming, busy, error,
    request() { if (a.live) { setError(''); setConfirming(true) } else void run() },
    confirm() { void run() },
    cancel() { setConfirming(false); setError('') },
  }
}

const btn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minWidth: 28, minHeight: 28, padding: '0 8px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const btnDanger: React.CSSProperties = { ...btn, borderColor: '#6b2c2c', color: 'var(--err)' }

export function CloseConfirm({ s }: { s: CloseState }) {
  if (!s.confirming && !s.error) return null
  return (
    <span role="group" aria-label="Confirmar fechamento" style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', padding: '6px 8px', borderBottom: '1px solid var(--border)' }}>
      {s.confirming && (
        <>
          <span style={{ fontSize: 13 }}>Fechar o terminal e encerrar o agente?</span>
          <button type="button" style={btnDanger} disabled={s.busy} onClick={s.confirm}>Sim, fechar</button>
          <button type="button" style={btn} disabled={s.busy} onClick={s.cancel}>Cancelar</button>
        </>
      )}
      {s.error && <span role="alert" style={{ fontSize: 13, color: 'var(--err)' }}>{s.error}</span>}
    </span>
  )
}
