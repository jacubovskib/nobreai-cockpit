import { Link } from 'react-router-dom'
import { useAccountSwitches, useCancelAccountSwitch, useDismissAccountSwitch, useReopenAccountSwitch, useRetryAccountSwitch } from '../../api/queries'
import type { AccountSwitch } from '../../api/types'
import { useWithProject } from '../../app/project'

const bar: React.CSSProperties = {
  display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '6px 10px', padding: '8px 12px', fontSize: 13,
  background: '#1E1A12', border: '1px solid #4A3B17', borderRadius: 8,
}
const btn: React.CSSProperties = {
  font: 'inherit', fontSize: 12, padding: '3px 10px', borderRadius: 6, border: '1px solid #4A505D', background: 'transparent', color: 'inherit', cursor: 'pointer',
}

const windowText = (w: AccountSwitch['window']) => (w === 'seven_day' ? 'semanal' : 'de 5h')

function providerTarget(s: AccountSwitch): string | null {
  const fromAg = s.from_agent || 'claude'
  const toAg = s.to_agent || 'claude'
  if (fromAg === toAg) return null
  if (toAg === 'agy') return 'Antigravity'
  if (toAg === 'codex') return 'Codex'
  if (toAg === 'kiro') return 'Kiro'
  if (toAg === 'claude') return s.to ? `Claude (${s.to})` : 'Claude'
  return toAg
}

// latestSwitch: a troca mais recente da sessão, do terminal ou, sem nenhum dos
// dois, do card.
export function latestSwitch(list: AccountSwitch[] | undefined, sessionId?: string, cardKey?: string, terminalId?: string): AccountSwitch | undefined {
  if (!Array.isArray(list)) return undefined
  const matchesTerminal = (s: AccountSwitch) =>
    !!terminalId && (s.terminal_id === terminalId || s.old_terminal_id === terminalId || s.new_terminal_id === terminalId)
  const mine = list.filter((s) => {
    if (sessionId && s.session_id === sessionId) return true
    if (matchesTerminal(s)) return true
    if (!sessionId && !terminalId && !!cardKey && s.card_key === cardKey) return true
    return false
  })
  return mine.reduce<AccountSwitch | undefined>((a, s) => (!a || Date.parse(s.created_at) >= Date.parse(a.created_at) ? s : a), undefined)
}

type SwitchMutation = { mutate(session: string): void; reset(): void; isPending: boolean; error: unknown }

// AccountSwitchActions: os botões da troca pelo estado dela, e o erro da última
// ação (o 409 do servidor) em texto ao lado. Serve à faixa e ao alerta do topo.
export function AccountSwitchActions({ s, btnStyle = btn, onNavigate }: { s: AccountSwitch; btnStyle?: React.CSSProperties; onNavigate?: () => void }) {
  const cancel = useCancelAccountSwitch()
  const reopen = useReopenAccountSwitch({ onNavigate })
  const retry = useRetryAccountSwitch({ onNavigate })
  const dismiss = useDismissAccountSwitch()
  const all: SwitchMutation[] = [cancel, reopen, retry, dismiss]
  const busy = all.some((m) => m.isPending)
  const run = (m: SwitchMutation) => {
    all.forEach((x) => { if (x !== m) x.reset() })
    m.mutate(s.session_id)
  }
  const button = (label: string, m: SwitchMutation) => (
    <button key={label} type="button" style={btnStyle} disabled={busy} onClick={() => run(m)}>{label}</button>
  )
  const waiting = s.state === 'pending' || s.state === 'held'
  let buttons: React.ReactNode = null
  if (s.state === 'refused') buttons = <>{button('Tentar de novo', retry)}{button('Dispensar', dismiss)}</>
  else if (s.state === 'done' && s.notice) buttons = button('Dispensar', dismiss)
  else if (s.state === 'failed' && !s.card_key) buttons = button('Dispensar', dismiss)
  else if (!s.platform && (waiting || s.state === 'cancelled')) buttons = button('Reabrir na plataforma', reopen)
  else if (s.platform && waiting && !s.forced) buttons = button('Cancelar troca', cancel)
  const found = all.find((m) => m.error)?.error
  // Recusada de novo: o motivo já está no texto da troca; não repete ao lado.
  const err = s.state === 'refused' && found instanceof Error && found.message === s.error ? undefined : found
  if (!buttons && !err) return null
  return (
    <>
      {buttons}
      {err != null && <span role="alert" style={{ color: 'var(--err)' }}>{err instanceof Error && err.message ? err.message : 'A ação falhou.'}</span>}
    </>
  )
}

// Aviso da troca de conta (manual ou automática): pendente, em andamento,
// recusada (com o motivo), com falha ou concluída com aviso (notice). No modo
// simples aparece só quando é troca manual ou há notice.
export function AccountSwitchBanner({
  sessionId,
  cardKey,
  terminalId,
  simple = false,
}: {
  sessionId?: string
  cardKey?: string
  terminalId?: string
  simple?: boolean
}) {
  const q = useAccountSwitches()
  const withP = useWithProject()
  const s = latestSwitch(q.data, sessionId, cardKey, terminalId)
  if (!s || s.state === 'cancelled') return null
  if (s.state === 'done' && !s.notice) return null
  if (simple && !s.manual && !s.notice) return null

  const key = s.card_key
  const provDest = providerTarget(s)
  const head = `Conta ${s.from} em ${Math.round(s.pct)}% do limite ${windowText(s.window)}.`
  let text: string
  let action: React.ReactNode = <AccountSwitchActions s={s} />
  if (s.state === 'done') {
    text = s.notice ?? ''
  } else if (s.state === 'refused') {
    text = provDest ? `Troca de agente recusada: ${s.error}` : `Troca de conta recusada: ${s.error}`
  } else if (s.state === 'running') {
    text = s.manual
      ? (provDest ? `Trocando para ${provDest}…` : `Trocando para a conta ${s.to}…`)
      : `Trocando de conta e reabrindo ${key}…`
  } else if (s.state === 'failed') {
    text = s.error || (key
      ? `Não foi possível trocar de conta e reabrir ${key}.`
      : (provDest ? 'Não foi possível trocar o agente deste terminal.' : 'Não foi possível trocar a conta deste terminal.'))
    action = key ? <Link to={withP(`/cards/${key}`)} style={btn}>Continuar no card</Link> : <AccountSwitchActions s={s} />
  } else if (s.manual) {
    text = provDest
      ? `Ao fim do turno, este terminal passa para ${provDest}.`
      : `Ao fim do turno, este terminal passa para a conta ${s.to}.`
  } else if (!s.platform) {
    text = `${head} Reabra ${key} na plataforma para seguir na conta ${s.to}.`
  } else if (s.forced) {
    text = `Limite da conta ${s.from} esgotado: reabrindo ${key} na conta ${s.to}.`
  } else {
    text = `${head} Ao fim do turno, ${key} reabre na conta ${s.to}.`
  }
  return (
    <div role="status" aria-label="Troca de conta" style={bar}>
      <span style={{ flex: '1 1 240px', minWidth: 0 }}>{text}</span>
      {action}
    </div>
  )
}
