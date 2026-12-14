import { useState } from 'react'
import { useAccountOptions, useRequestAccountSwitch } from '../../api/queries'
import type { AccountOption } from '../../api/types'

const selectStyle: React.CSSProperties = {
  font: 'inherit',
  fontSize: 11.5,
  color: 'var(--text-2)',
  background: 'transparent',
  border: '1px solid var(--border)',
  borderRadius: 5,
  padding: '1px 6px',
  cursor: 'pointer',
}

const confirmBox: React.CSSProperties = {
  display: 'inline-flex',
  flexWrap: 'wrap',
  alignItems: 'center',
  gap: '4px 8px',
  padding: '4px 8px',
  fontSize: 12,
  background: '#1E1A12',
  border: '1px solid #4A3B17',
  borderRadius: 6,
  color: 'var(--text)',
}

const confirmBtn: React.CSSProperties = {
  font: 'inherit',
  fontSize: 11.5,
  padding: '2px 8px',
  borderRadius: 5,
  border: '1px solid #4A505D',
  background: 'transparent',
  color: 'inherit',
  cursor: 'pointer',
}

// AccountPicker substitui o texto "Conta: X" por um seletor quando há outras
// contas disponíveis na empresa do projeto para aquele terminal da plataforma.
export function AccountPicker({
  terminalId,
  account,
  style,
}: {
  terminalId: string
  account: string | undefined
  style?: React.CSSProperties
}) {
  const q = useAccountOptions()
  const req = useRequestAccountSwitch()
  const [picked, setPicked] = useState<AccountOption | null>(null)

  const info = q.data?.[terminalId]
  const opts = info?.options ?? []

  if (opts.length === 0) {
    if (!account) return null
    return <span style={{ color: 'var(--text-2)', ...style }}>Conta: {account}</span>
  }

  const stop = (e: React.SyntheticEvent) => e.stopPropagation()

  if (picked) {
    const parts = [
      `Trocar este terminal para a conta ${picked.name}? A conversa e a memória do projeto passam para ela. Comandos e subagentes em segundo plano deste terminal serão encerrados.`,
    ]
    if (picked.over_limit) {
      parts.push(`A conta ${picked.name} está em ${Math.round(picked.pct)}%.`)
    }
    if (info?.turn_open) {
      parts.push('A troca acontece ao fim do turno.')
    }
    return (
      <span style={confirmBox} onClick={stop} onMouseDown={stop} onDoubleClick={stop}>
        <span>{parts.join(' ')}</span>
        <button
          type="button"
          style={confirmBtn}
          disabled={req.isPending}
          onClick={() => req.mutate({ terminal_id: terminalId, to: picked.name }, { onSuccess: () => setPicked(null) })}
        >
          Trocar
        </button>
        <button
          type="button"
          style={confirmBtn}
          disabled={req.isPending}
          onClick={() => { req.reset(); setPicked(null) }}
        >
          Cancelar
        </button>
        {req.error != null && (
          <span role="alert" style={{ color: 'var(--err)' }}>
            {req.error instanceof Error && req.error.message ? req.error.message : 'Não foi possível pedir a troca.'}
          </span>
        )}
      </span>
    )
  }

  const label = account || info?.current || ''
  return (
    <select
      aria-label="Conta do terminal"
      value=""
      style={{ ...selectStyle, ...style }}
      onClick={stop}
      onMouseDown={stop}
      onDoubleClick={stop}
      onChange={(e) => {
        const found = opts.find((o) => o.name === e.target.value) ?? null
        req.reset()
        setPicked(found)
      }}
    >
      <option value="">Conta: {label}</option>
      {opts.map((o) => (
        <option key={o.name} value={o.name} disabled={!o.logged_in}>
          {o.logged_in ? `${o.name} · ${Math.round(o.pct)}%` : `${o.name} (sem login)`}
        </option>
      ))}
    </select>
  )
}
