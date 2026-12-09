import { useSyncExternalStore } from 'react'
import type { Activity, TerminalInfo } from '../../api/terminals'

export const ACTIVITY_TEXT: Record<Activity, string> = {
  implementando: 'Implementando',
  aguardando: 'Aguardando você',
  concluido: 'Concluído',
}

// activityOf é o estado do terminal vivo; sem sinal, encerrado ou valor que
// esta UI não conhece (daemon mais novo) é undefined: nunca se inventa um.
export function activityOf(t: TerminalInfo): Activity | undefined {
  if (t.ended_at) return undefined
  const a = t.activity
  return a !== undefined && Object.prototype.hasOwnProperty.call(ACTIVITY_TEXT, a) ? a : undefined
}

// Visitas: o instante (ms) em que você viu cada terminal. Só em memória.
const seen = new Map<string, number>()
const subs = new Set<() => void>()
let version = 0

export function markSeen(id: string, at: number = Date.now()) {
  if ((seen.get(id) ?? -Infinity) >= at) return
  seen.set(id, at)
  version++
  subs.forEach((f) => f())
}

// resetSeen limpa as visitas (testes).
export function resetSeen() {
  seen.clear()
  version++
  subs.forEach((f) => f())
}

// isSeen: você visitou o terminal em ou depois da última mudança de estado.
export function isSeen(t: TerminalInfo): boolean {
  const s = seen.get(t.id)
  if (s === undefined) return false
  const at = t.activity_at ? Date.parse(t.activity_at) : NaN
  return Number.isNaN(at) ? true : s >= at
}

// useSeen faz o componente reler isSeen quando markSeen roda.
export function useSeen(): void {
  useSyncExternalStore(
    (cb) => { subs.add(cb); return () => { subs.delete(cb) } },
    () => version,
    () => version,
  )
}
