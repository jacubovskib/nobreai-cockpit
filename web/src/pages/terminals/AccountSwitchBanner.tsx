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

// latestSwitch: a troca mais recente da sessão (ou, sem sessão, do card).
export function latestSwitch(list: AccountSwitch[] | undefined, sessionId?: string, cardKey?: string): AccountSwitch | undefined {
  if (!Array.isArray(list)) return undefined
  const mine = list.filter((s) => (sessionId ? s.session_id === sessionId : !!cardKey && s.card_key === cardKey))
  return mine.reduce<AccountSwitch | undefined>((a, s) => (!a || Date.parse(s.created_at) >= Date.parse(a.created_at) ? s : a), undefined)
}

type SwitchMutation = { mutate(session: string): void; reset(): void; isPending: boolean; error: unknown }

// AccountSwitchActions: os botões da troca pelo estado dela, e o erro da última
// ação (o 409 do servidor) em texto ao lado. Serve à faixa e ao alerta do topo.
// Recusada: Tentar de novo e Dispensar. Do sistema (pendente, segurada ou
// cancelada): Reabrir na plataforma. Da plataforma, pendente ou segurada e não
// forçada: Cancelar troca. Nos outros estados, nenhum botão. onNavigate roda
// quando Reabrir ou Tentar de novo seguem para o terminal novo.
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

// Aviso da troca de conta por limite: pendente, em andamento, recusada (com o
// motivo) ou com falha. Cancelada (também a recusada dispensada) e concluída
// não mostram nada.
export function AccountSwitchBanner({ sessionId, cardKey }: { sessionId?: string; cardKey?: string }) {
  const q = useAccountSwitches()
  const withP = useWithProject()
  const s = latestSwitch(q.data, sessionId, cardKey)
  if (!s || s.state === 'cancelled' || s.state === 'done') return null

  const key = s.card_key
  const head = `Conta ${s.from} em ${Math.round(s.pct)}% do limite ${windowText(s.window)}.`
  let text: string
  let action: React.ReactNode = <AccountSwitchActions s={s} />
  if (s.state === 'refused') {
    text = `Troca de conta recusada: ${s.error}`
  } else if (s.state === 'running') {
    text = `Trocando de conta e reabrindo ${key}…`
  } else if (s.state === 'failed') {
    text = s.error || `Não foi possível trocar de conta e reabrir ${key}.`
    action = <Link to={withP(`/cards/${key}`)} style={btn}>Continuar no card</Link>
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
