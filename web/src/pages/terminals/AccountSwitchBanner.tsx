import { Link, useNavigate } from 'react-router-dom'
import { useAccountSwitches, useCancelAccountSwitch, useReopenAccountSwitch } from '../../api/queries'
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

// Aviso da troca de conta por limite: pendente, em andamento ou com falha.
// Cancelada e concluída não mostram nada.
export function AccountSwitchBanner({ sessionId, cardKey }: { sessionId?: string; cardKey?: string }) {
  const q = useAccountSwitches()
  const cancel = useCancelAccountSwitch()
  const reopen = useReopenAccountSwitch()
  const navigate = useNavigate()
  const withP = useWithProject()
  const s = latestSwitch(q.data, sessionId, cardKey)
  if (!s || s.state === 'cancelled' || s.state === 'done') return null

  const key = s.card_key
  const head = `Conta ${s.from} em ${Math.round(s.pct)}% do limite ${windowText(s.window)}.`
  let text: string
  let action: React.ReactNode = null
  if (s.state === 'running') {
    text = `Trocando de conta e reabrindo ${key}…`
  } else if (s.state === 'failed') {
    text = s.error || `Não foi possível trocar de conta e reabrir ${key}.`
    action = <Link to={withP(`/cards/${key}`)} style={btn}>Continuar no card</Link>
  } else if (!s.platform) {
    text = `${head} Reabra ${key} na plataforma para seguir na conta ${s.to}.`
    action = (
      <button
        type="button"
        style={btn}
        disabled={reopen.isPending}
        onClick={() => reopen.mutate(s.session_id, { onSuccess: (r) => { if (r?.terminal_id) navigate(`/terminals?id=${encodeURIComponent(r.terminal_id)}`) } })}
      >
        Reabrir na plataforma
      </button>
    )
  } else if (s.forced) {
    text = `Limite da conta ${s.from} esgotado: reabrindo ${key} na conta ${s.to}.`
  } else {
    text = `${head} Ao fim do turno, ${key} reabre na conta ${s.to}.`
    action = (
      <button type="button" style={btn} disabled={cancel.isPending} onClick={() => cancel.mutate(s.session_id)}>
        Cancelar troca
      </button>
    )
  }
  const err = cancel.error ?? reopen.error
  return (
    <div role="status" aria-label="Troca de conta" style={bar}>
      <span style={{ flex: '1 1 240px', minWidth: 0 }}>{text}</span>
      {action}
      {err && <span role="alert" style={{ color: 'var(--err)' }}>{err instanceof Error && err.message ? err.message : 'A ação falhou.'}</span>}
    </div>
  )
}
