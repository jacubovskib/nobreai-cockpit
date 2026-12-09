import { describe, expect, it, vi } from 'vitest'
import { createSoundEngine } from './terminalSound'

interface Osc { frequency: { value: number }; type: string; started: number[]; stopped: number[] }
interface Gn { peak: number }

// AudioContext falso: registra osciladores (frequência, início) e o pico de
// ganho de cada tom.
function fakeContext(state: 'running' | 'suspended' = 'running', resume?: () => Promise<void>) {
  const ctx = {
    state,
    currentTime: 10,
    destination: {},
    oscs: [] as Osc[],
    gains: [] as Gn[],
    resume: vi.fn(resume ?? (async () => { ctx.state = 'running' })),
    createOscillator() {
      const o: Osc = { frequency: { value: 0 }, type: '', started: [], stopped: [] }
      this.oscs.push(o)
      return { ...o, set type(v: string) { o.type = v }, frequency: o.frequency, connect: vi.fn(), start: (t: number) => o.started.push(t), stop: (t: number) => o.stopped.push(t) }
    },
    createGain() {
      const g: Gn = { peak: 0 }
      this.gains.push(g)
      const note = (v: number) => { g.peak = Math.max(g.peak, v) }
      return { gain: { value: 0, setValueAtTime: note, linearRampToValueAtTime: note }, connect: vi.fn() }
    },
  }
  return ctx
}

const engineWith = (ctx: ReturnType<typeof fakeContext> | undefined) => createSoundEngine({ createContext: () => ctx as unknown as AudioContext | undefined })

describe('createSoundEngine', () => {
  it('antes do unlock, play devolve false e não cria nada', () => {
    const created = vi.fn()
    const e = createSoundEngine({ createContext: () => { created(); return undefined } })
    expect(e.isUnlocked()).toBe(false)
    expect(e.play('aguardando', 60)).toBe(false)
    expect(created).not.toHaveBeenCalled()
  })

  it.each([
    ['implementando', 1, [880]],
    ['aguardando', 2, [784, 1046]],
    ['concluido', 3, [523, 659, 784]],
  ] as const)('com contexto running, %s agenda %i oscilador(es)', (state, n, freqs) => {
    const ctx = fakeContext()
    const e = engineWith(ctx)
    e.unlock()
    expect(e.isUnlocked()).toBe(true)
    expect(e.play(state, 60)).toBe(true)
    expect(ctx.oscs).toHaveLength(n)
    expect(ctx.oscs.map((o) => o.frequency.value)).toEqual(freqs)
    expect(ctx.oscs.every((o) => o.started.length === 1 && o.started[0] >= 10 && o.stopped.length === 1)).toBe(true)
  })

  it('os tons do acorde e do aviso saem em tempos diferentes', () => {
    const ctx = fakeContext()
    const e = engineWith(ctx)
    e.unlock()
    e.play('concluido', 60)
    const starts = ctx.oscs.map((o) => o.started[0])
    expect(starts[1]).toBeGreaterThan(starts[0])
    expect(starts[2]).toBeGreaterThan(starts[1])
  })

  it('contexto suspended cujo resume rejeita continua bloqueado', async () => {
    const ctx = fakeContext('suspended', async () => { throw new Error('bloqueado') })
    const e = engineWith(ctx)
    e.unlock()
    await Promise.resolve()
    await Promise.resolve()
    expect(e.isUnlocked()).toBe(false)
    expect(e.play('aguardando', 60)).toBe(false)
    expect(ctx.oscs).toHaveLength(0)
  })

  it('suspended que o resume libera destrava e avisa quem assina', async () => {
    const ctx = fakeContext('suspended')
    const e = engineWith(ctx)
    const cb = vi.fn()
    e.subscribe(cb)
    e.unlock()
    await vi.waitFor(() => expect(e.isUnlocked()).toBe(true))
    expect(cb).toHaveBeenCalled()
  })

  it('createContext que lança ou devolve undefined não lança', () => {
    const a = createSoundEngine({ createContext: () => { throw new Error('sem áudio') } })
    expect(() => a.unlock()).not.toThrow()
    expect(a.isUnlocked()).toBe(false)
    expect(a.play('concluido', 60)).toBe(false)
    const b = engineWith(undefined)
    expect(() => b.unlock()).not.toThrow()
    expect(b.play('concluido', 60)).toBe(false)
  })

  it('contexto que lança ao tocar: play devolve false, sem exceção', () => {
    const ctx = fakeContext()
    ctx.createOscillator = () => { throw new Error('quebrou') }
    const e = engineWith(ctx)
    e.unlock()
    expect(() => e.play('aguardando', 60)).not.toThrow()
    expect(e.play('aguardando', 60)).toBe(false)
  })

  it('volume 0 não toca; o ganho escala com o volume', () => {
    const ctx = fakeContext()
    const e = engineWith(ctx)
    e.unlock()
    expect(e.play('aguardando', 0)).toBe(false)
    expect(ctx.oscs).toHaveLength(0)
    e.play('aguardando', 100)
    e.play('aguardando', 50)
    const [full, half] = [ctx.gains[0].peak, ctx.gains[2].peak]
    expect(full).toBeGreaterThan(0)
    expect(half).toBeCloseTo(full / 2, 5)
  })

  it('implementando é mais suave que aguardando no mesmo volume', () => {
    const ctx = fakeContext()
    const e = engineWith(ctx)
    e.unlock()
    e.play('aguardando', 100)
    e.play('implementando', 100)
    expect(ctx.gains[2].peak).toBeCloseTo(0.4 * ctx.gains[0].peak, 5)
  })
})
