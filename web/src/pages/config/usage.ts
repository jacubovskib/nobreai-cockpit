// Uso das janelas do plano (5h e semanal) nos cartões das contas do Claude.

export interface UsageWindow { used_pct: number; resets_at?: string | null; expired?: boolean }

// windowView: sem leitura, leitura vencida pelo daemon ou reinício já passado
// pelo relógio dão "sem leitura", nunca o percentual antigo.
export function windowView(w?: UsageWindow | null, now = Date.now()): { label: string; pct: number | null } {
  if (!w || typeof w.used_pct !== 'number' || w.expired) return { label: 'sem leitura', pct: null }
  if (w.resets_at && new Date(w.resets_at).getTime() <= now) return { label: 'sem leitura', pct: null }
  return { label: `${Math.round(w.used_pct)}%`, pct: w.used_pct }
}

const WEEKDAYS = ['dom', 'seg', 'ter', 'qua', 'qui', 'sex', 'sáb']
const pad = (n: number) => String(n).padStart(2, '0')

// resetLabel: "reinicia 12:40"; na semanal, "reinicia sex 00:00".
export function resetLabel(iso: string, weekday: boolean): string {
  const at = new Date(iso)
  return `reinicia ${weekday ? `${WEEKDAYS[at.getDay()]} ` : ''}${pad(at.getHours())}:${pad(at.getMinutes())}`
}
