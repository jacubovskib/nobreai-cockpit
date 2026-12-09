import { useEffect, useRef } from 'react'
import { useSettings } from '../api/queries'
import { useTerminals, type Activity, type TerminalInfo } from '../api/terminals'
import { activityOf } from '../pages/terminals/activity'
import { soundEngine } from './terminalSound'

// No máximo um som por estado a cada 2 s; sons juntos saem escalonados.
const MIN_GAP_MS = 2000
const STAGGER_MS = 300
// Prioridade quando mais de um estado muda ao mesmo tempo.
const ORDER: Activity[] = ['aguardando', 'concluido', 'implementando']

// planSounds decide, entre duas listas consecutivas, quais estados tocam: a
// diferença (terminal que entrou num estado), nunca o estado inicial (prev
// nulo = primeira lista, só forma a base). Um estado desligado ou tocado há
// menos de 2 s fica de fora, e vários terminais no mesmo estado valem um som.
export function planSounds(
  prev: Map<string, Activity | undefined> | null,
  list: TerminalInfo[],
  enabled: Record<Activity, boolean>,
  last: Partial<Record<Activity, number>>,
  nowMs: number,
): Activity[] {
  if (!prev) return []
  const hit = new Set<Activity>()
  for (const t of list) {
    const a = activityOf(t)
    if (!a || prev.get(t.id) === a || !enabled[a]) continue
    const at = last[a]
    if (at !== undefined && nowMs - at < MIN_GAP_MS) continue
    hit.add(a)
  }
  return ORDER.filter((a) => hit.has(a))
}

// useTerminalSound toca o som de cada mudança de estado dos terminais, em
// qualquer tela. O áudio é liberado no primeiro gesto do usuário.
export function useTerminalSound(): void {
  const terminals = useTerminals().data
  const settings = useSettings().data
  const prev = useRef<Map<string, Activity | undefined> | null>(null)
  const last = useRef<Partial<Record<Activity, number>>>({})
  const timers = useRef(new Set<ReturnType<typeof setTimeout>>())

  useEffect(() => {
    const unlock = () => {
      window.removeEventListener('pointerdown', unlock)
      window.removeEventListener('keydown', unlock)
      soundEngine.unlock()
    }
    window.addEventListener('pointerdown', unlock)
    window.addEventListener('keydown', unlock)
    const pending = timers.current
    return () => {
      window.removeEventListener('pointerdown', unlock)
      window.removeEventListener('keydown', unlock)
      pending.forEach(clearTimeout)
      pending.clear()
    }
  }, [])

  useEffect(() => {
    if (!Array.isArray(terminals)) return // carregando ou erro: a base fica
    const before = prev.current
    prev.current = new Map(terminals.map((t) => [t.id, activityOf(t)]))
    // A base anda mesmo com o som desligado: ligar depois não toca "o que já estava".
    if (settings?.terminal_sound === false) return
    const enabled: Record<Activity, boolean> = {
      implementando: settings?.terminal_sound_working ?? false,
      aguardando: settings?.terminal_sound_waiting ?? true,
      concluido: settings?.terminal_sound_done ?? true,
    }
    const now = Date.now()
    const volume = settings?.terminal_sound_volume ?? 60
    planSounds(before, terminals, enabled, last.current, now).forEach((state, i) => {
      last.current[state] = now
      const id = setTimeout(() => {
        timers.current.delete(id)
        soundEngine.play(state, volume)
      }, i * STAGGER_MS)
      timers.current.add(id)
    })
  }, [terminals, settings])
}
