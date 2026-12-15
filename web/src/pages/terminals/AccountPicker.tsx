import { useEffect, useState } from 'react'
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

function optionValue(o: AccountOption): string {
  const ag = o.agent ?? 'claude'
  if (ag === 'claude' && o.same_conversation !== false) {
    return o.account || o.name
  }
  return `${ag}:${o.account ?? ''}`
}

function optionText(o: AccountOption): string {
  const base = o.label || o.name
  if (!o.logged_in) return `${base} (sem login)`
  const isNamedClaude = (o.agent ?? 'claude') === 'claude' && !!(o.account || (o.name && o.name !== 'claude'))
  if (o.has_pct === true || (o.has_pct === undefined && isNamedClaude)) return `${base} · ${Math.round(o.pct)}%`
  return base
}

// AccountPicker substitui o texto "Conta: X" por um seletor quando há outras
// contas do Claude ou outros agentes permitidos pela empresa do projeto.
export function AccountPicker({
  terminalId,
  account,
  agent,
  cardKey,
  style,
}: {
  terminalId: string
  account: string | undefined
  agent?: string
  cardKey?: string
  style?: React.CSSProperties
}) {
  const q = useAccountOptions()
  const req = useRequestAccountSwitch()
  const [picked, setPicked] = useState<AccountOption | null>(null)

  useEffect(() => {
    setPicked(null)
    req.reset()
  }, [terminalId])

  const info = q.data?.[terminalId]
  const opts = info?.options ?? []

  if (opts.length === 0) {
    if (!account) return null
    return <span style={{ color: 'var(--text-2)', ...style }}>Conta: {account}</span>
  }

  const stop = (e: React.SyntheticEvent) => e.stopPropagation()
  const curAgent = info?.agent ?? agent ?? 'claude'

  if (picked) {
    const destAgent = picked.agent ?? 'claude'
    const sameConv = picked.same_conversation ?? (curAgent === 'claude' && destAgent === 'claude')
    const destLabel = picked.label || picked.name
    const parts: string[] = []
    if (sameConv) {
      parts.push(
        `Trocar este terminal para a conta ${picked.account || picked.name}? A conversa e a memória do projeto passam para ela. Comandos e subagentes em segundo plano deste terminal serão encerrados.`,
      )
      if (picked.over_limit) parts.push(`A conta ${picked.account || picked.name} está em ${Math.round(picked.pct)}%.`)
    } else {
      if (cardKey) {
        parts.push(
          `Trocar este terminal para ${destLabel}? O card ${cardKey} será reaberto numa conversa nova levando o pacote de retomada e as últimas trocas desta conversa. Comandos e subagentes em segundo plano deste terminal serão encerrados.`,
        )
      } else {
        parts.push(
          `Trocar este terminal para ${destLabel}? Uma conversa nova será aberta no mesmo diretório levando as últimas trocas desta conversa. Comandos e subagentes em segundo plano deste terminal serão encerrados.`,
        )
      }
      if (picked.over_limit) parts.push(`${destLabel} está em ${Math.round(picked.pct)}%.`)
    }
    if (info?.turn_open) {
      parts.push('A troca acontece ao fim do turno.')
    }

    const submit = () => {
      const body: { terminal_id: string; to?: string; to_agent?: string } = { terminal_id: terminalId }
      if (sameConv) {
        body.to = picked.account || picked.name
      } else {
        body.to_agent = destAgent
        if (picked.account) body.to = picked.account
      }
      req.mutate(body, { onSuccess: () => setPicked(null) })
    }

    return (
      <span style={confirmBox} onClick={stop} onMouseDown={stop} onDoubleClick={stop}>
        <span>{parts.join(' ')}</span>
        <button type="button" style={confirmBtn} disabled={req.isPending} onClick={submit}>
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
  const placeholder = label ? `Conta: ${label}` : 'Trocar agente…'
  const claudeOpts = opts.filter((o) => (o.agent ?? 'claude') === 'claude')
  const otherOpts = opts.filter((o) => o.agent && o.agent !== 'claude')
  const grouped = claudeOpts.length > 0 && otherOpts.length > 0

  const renderOpt = (o: AccountOption) => (
    <option key={optionValue(o)} value={optionValue(o)} disabled={!o.logged_in}>
      {optionText(o)}
    </option>
  )

  return (
    <select
      aria-label="Conta do terminal"
      value=""
      style={{ ...selectStyle, ...style }}
      onClick={stop}
      onMouseDown={stop}
      onDoubleClick={stop}
      onChange={(e) => {
        const found = opts.find((o) => optionValue(o) === e.target.value) ?? null
        req.reset()
        setPicked(found)
      }}
    >
      <option value="">{placeholder}</option>
      {grouped ? (
        <>
          <optgroup label="Contas do Claude">{claudeOpts.map(renderOpt)}</optgroup>
          <optgroup label="Outros agentes">{otherOpts.map(renderOpt)}</optgroup>
        </>
      ) : (
        opts.map(renderOpt)
      )}
    </select>
  )
}
