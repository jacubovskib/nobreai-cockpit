import type { Activity, TerminalInfo } from '../../api/terminals'

export const ACTIVITY_TEXT: Record<Activity, string> = {
  implementando: 'Implementando',
  aguardando: 'Aguardando você',
  concluido: 'Concluído',
}

// O selo visual dos terminais é o TerminalStateBadge (terminalActivity.ts);
// este estado, vindo dos hooks pelo daemon, alimenta o som dos terminais.
// activityOf é o estado do terminal vivo; sem sinal, encerrado ou valor que
// esta UI não conhece (daemon mais novo) é undefined: nunca se inventa um.
export function activityOf(t: TerminalInfo): Activity | undefined {
  if (t.ended_at) return undefined
  const a = t.activity
  return a !== undefined && Object.prototype.hasOwnProperty.call(ACTIVITY_TEXT, a) ? a : undefined
}
