import { useSyncExternalStore } from 'react'
import type { Activity } from '../api/terminals'

// Um tom: frequência (Hz), início (s depois de agora) e duração (s).
interface Tone { hz: number; at: number; dur: number }

// Os tons de cada estado, sintetizados (sem arquivos de áudio). level é a
// fração do volume: implementando é um toque suave.
const SOUNDS: Record<Activity, { level: number; tones: Tone[] }> = {
  implementando: { level: 0.4, tones: [{ hz: 880, at: 0, dur: 0.08 }] },
  aguardando: { level: 1, tones: [{ hz: 784, at: 0, dur: 0.14 }, { hz: 1046, at: 0.23, dur: 0.14 }] },
  concluido: { level: 1, tones: [{ hz: 523, at: 0, dur: 0.09 }, { hz: 659, at: 0.05, dur: 0.09 }, { hz: 784, at: 0.1, dur: 0.09 }] },
}

// Ataque e queda de 10 ms: sem estalo no começo e no fim do tom.
const EDGE = 0.01
// Acima disto o pico do ganho distorce vários tons somados.
const HEADROOM = 0.5

export interface SoundEngine {
  // unlock cria e retoma o contexto de áudio; só vale dentro de um gesto do usuário.
  unlock(): void
  isUnlocked(): boolean
  subscribe(cb: () => void): () => void
  // play toca o som do estado com volume de 0 a 100; false se não tocou
  // (bloqueado, sem contexto, volume 0 ou erro). Nunca lança.
  play(state: Activity, volume: number): boolean
}

const defaultContext = (): AudioContext | undefined => {
  const w = window as unknown as { AudioContext?: typeof AudioContext; webkitAudioContext?: typeof AudioContext }
  const C = w.AudioContext ?? w.webkitAudioContext
  return C ? new C() : undefined
}

export function createSoundEngine(deps: { createContext?: () => AudioContext | undefined } = {}): SoundEngine {
  const create = deps.createContext ?? defaultContext
  let ctx: AudioContext | undefined
  let unlocked = false
  const subs = new Set<() => void>()
  const set = (v: boolean) => {
    if (unlocked === v) return
    unlocked = v
    subs.forEach((f) => f())
  }
  const sync = () => set(!!ctx && ctx.state === 'running')

  return {
    unlock() {
      try {
        ctx ??= create()
        if (!ctx) return
        const c = ctx
        const r = c.resume?.()
        sync()
        if (!unlocked) Promise.resolve(r).then(sync, () => {})
      } catch {
        // Sem áudio neste navegador: segue em silêncio.
      }
    },
    isUnlocked: () => unlocked,
    subscribe(cb) {
      subs.add(cb)
      return () => { subs.delete(cb) }
    },
    play(state, volume) {
      const c = ctx
      if (!unlocked || !c || !(volume > 0)) return false
      try {
        if (c.state !== 'running') {
          set(false)
          void c.resume?.().then(sync, () => {})
          return false
        }
        const { level, tones } = SOUNDS[state]
        const peak = level * HEADROOM * (Math.min(volume, 100) / 100)
        const t0 = c.currentTime
        for (const tone of tones) {
          const osc = c.createOscillator()
          const gain = c.createGain()
          const s = t0 + tone.at
          const e = s + tone.dur
          osc.type = 'sine'
          osc.frequency.value = tone.hz
          gain.gain.setValueAtTime(0, s)
          gain.gain.linearRampToValueAtTime(peak, s + EDGE)
          gain.gain.setValueAtTime(peak, e - EDGE)
          gain.gain.linearRampToValueAtTime(0, e)
          osc.connect(gain)
          gain.connect(c.destination)
          osc.start(s)
          osc.stop(e + EDGE)
        }
        return true
      } catch {
        return false
      }
    },
  }
}

// Instância única do app.
export const soundEngine = createSoundEngine()

// useSoundUnlocked: o áudio já foi liberado por um gesto?
export function useSoundUnlocked(): boolean {
  return useSyncExternalStore(soundEngine.subscribe, soundEngine.isUnlocked, () => false)
}
