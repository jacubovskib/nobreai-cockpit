import { act, renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Activity, TerminalInfo } from '../api/terminals'
import type { Settings } from '../api/types'

const play = vi.fn(() => true)
const unlock = vi.fn()
vi.mock('./terminalSound', () => ({
  soundEngine: { play: (...a: unknown[]) => (play as (...x: unknown[]) => boolean)(...a), unlock: () => unlock(), isUnlocked: () => true, subscribe: () => () => {} },
  useSoundUnlocked: () => true,
}))

import { planSounds, useTerminalSound } from './useTerminalSound'

const term = (id: string, activity?: Activity, o: Partial<TerminalInfo> = {}): TerminalInfo => ({
  id, card_key: 'NAC-7', agent: 'claude', origin: 'cockpit', title: '', pid: 1,
  started_at: '2026-12-09T10:00:00Z', ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 1, activity, ...o,
})
const ALL: Record<Activity, boolean> = { implementando: true, aguardando: true, concluido: true }
const prevOf = (...l: TerminalInfo[]) => new Map(l.map((t) => [t.id, t.activity as Activity | undefined]))

describe('planSounds', () => {
  it('a primeira lista (prev nulo) não toca, mesmo com vários aguardando', () => {
    expect(planSounds(null, [term('a', 'aguardando'), term('b', 'aguardando')], ALL, {}, 0)).toEqual([])
  })
  it('implementando para aguardando toca aguardando; o mesmo estado em duas listas não toca', () => {
    expect(planSounds(prevOf(term('a', 'implementando')), [term('a', 'aguardando')], ALL, {}, 0)).toEqual(['aguardando'])
    expect(planSounds(prevOf(term('a', 'aguardando')), [term('a', 'aguardando')], ALL, {}, 0)).toEqual([])
  })
  it('vários terminais para o mesmo estado: o estado uma vez', () => {
    const prev = prevOf(term('a', 'implementando'), term('b', 'implementando'))
    expect(planSounds(prev, [term('a', 'concluido'), term('b', 'concluido')], ALL, {}, 0)).toEqual(['concluido'])
  })
  it('estado desligado nas configurações não entra', () => {
    expect(planSounds(prevOf(term('a', 'implementando')), [term('a', 'concluido')], { ...ALL, concluido: false }, {}, 0)).toEqual([])
  })
  it('tocado há menos de 2000 ms não entra; com 2000 ms entra', () => {
    const prev = prevOf(term('a', 'implementando'))
    const next = [term('a', 'concluido')]
    expect(planSounds(prev, next, ALL, { concluido: 1000 }, 2999)).toEqual([])
    expect(planSounds(prev, next, ALL, { concluido: 1000 }, 3000)).toEqual(['concluido'])
  })
  it('terminal novo que aparece depois da primeira lista já concluído conta', () => {
    expect(planSounds(prevOf(), [term('n', 'concluido')], ALL, {}, 0)).toEqual(['concluido'])
  })
  it('terminal que some ou termina não toca', () => {
    const prev = prevOf(term('a', 'aguardando'), term('b', 'aguardando'))
    expect(planSounds(prev, [term('b', 'aguardando', { ended_at: '2026-12-09T11:00:00Z' })], ALL, {}, 0)).toEqual([])
  })
  it('sem estado para implementando e concluido para implementando contam', () => {
    expect(planSounds(prevOf(term('a')), [term('a', 'implementando')], ALL, {}, 0)).toEqual(['implementando'])
    expect(planSounds(prevOf(term('a', 'concluido')), [term('a', 'implementando')], ALL, {}, 0)).toEqual(['implementando'])
  })
  it('ordem de prioridade: aguardando, concluido, implementando', () => {
    const prev = prevOf(term('a'), term('b'), term('c'))
    expect(planSounds(prev, [term('a', 'implementando'), term('b', 'concluido'), term('c', 'aguardando')], ALL, {}, 0))
      .toEqual(['aguardando', 'concluido', 'implementando'])
  })
})

function setup(settings: Partial<Settings> | undefined = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  if (settings) qc.setQueryData(['settings'], settings)
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  const r = renderHook(() => useTerminalSound(), { wrapper })
  // O React Query entrega a mudança num timer de 0 ms: com timers falsos, avança só esse.
  const feed = (l: TerminalInfo[] | undefined) => act(() => { qc.setQueryData(['terminals'], l); vi.advanceTimersByTime(0) })
  return { qc, feed, ...r }
}

beforeEach(() => {
  vi.useFakeTimers()
  play.mockClear()
  unlock.mockClear()
  vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {}))) // a lista só vem do setQueryData
})
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

describe('useTerminalSound', () => {
  it('a primeira lista só forma a base; a seguinte toca', () => {
    const { feed } = setup()
    feed([term('a', 'implementando'), term('b', 'aguardando')])
    act(() => { vi.advanceTimersByTime(2000) })
    expect(play).not.toHaveBeenCalled()
    feed([term('a', 'concluido'), term('b', 'aguardando')])
    act(() => { vi.advanceTimersByTime(2000) })
    expect(play).toHaveBeenCalledTimes(1)
    expect(play).toHaveBeenCalledWith('concluido', 60)
  })

  it('lista indefinida (carregando ou erro) não zera a base', () => {
    const { feed } = setup()
    feed([term('a', 'implementando')])
    feed(undefined)
    feed([term('a', 'concluido')])
    act(() => { vi.advanceTimersByTime(1000) })
    expect(play).toHaveBeenCalledWith('concluido', 60)
  })

  it('com terminal_sound false nada toca, mas a base segue: ligar depois não toca o que já estava', () => {
    const { feed, qc } = setup({ terminal_sound: false })
    feed([term('a', 'implementando')])
    feed([term('a', 'concluido')])
    act(() => { vi.advanceTimersByTime(1000) })
    expect(play).not.toHaveBeenCalled()
    act(() => { qc.setQueryData(['settings'], { terminal_sound: true }); vi.advanceTimersByTime(0) })
    feed([term('a', 'concluido'), term('b', 'concluido')]) // b é novo: toca; a já estava
    act(() => { vi.advanceTimersByTime(1000) })
    expect(play).toHaveBeenCalledTimes(1)
  })

  it('volume e estados vêm das configurações; ausentes caem nos padrões', () => {
    const { feed } = setup({ terminal_sound_volume: 30, terminal_sound_done: false, terminal_sound_working: true })
    feed([term('a', 'aguardando'), term('b', 'aguardando')])
    feed([term('a', 'concluido'), term('b', 'implementando')])
    act(() => { vi.advanceTimersByTime(1000) })
    expect(play.mock.calls).toEqual([['implementando', 30]])
  })

  it('sem configurações carregadas usa os padrões (implementando mudo)', () => {
    const { feed } = setup(undefined)
    feed([term('a')])
    feed([term('a', 'implementando')])
    act(() => { vi.advanceTimersByTime(1000) })
    expect(play).not.toHaveBeenCalled()
    feed([term('a', 'aguardando')])
    act(() => { vi.advanceTimersByTime(1000) })
    expect(play).toHaveBeenCalledWith('aguardando', 60)
  })

  it('rajada de dez terminais concluídos toca uma vez; nova rajada dentro de 2 s não toca', () => {
    const { feed } = setup()
    const ids = Array.from({ length: 10 }, (_, i) => `t${i}`)
    feed(ids.map((id) => term(id, 'implementando')))
    feed(ids.map((id) => term(id, 'concluido')))
    act(() => { vi.advanceTimersByTime(500) })
    expect(play).toHaveBeenCalledTimes(1)
    feed(ids.map((id) => term(id, 'implementando')))
    feed(ids.map((id) => term(id, 'concluido')))
    act(() => { vi.advanceTimersByTime(500) })
    expect(play).toHaveBeenCalledTimes(1)
    act(() => { vi.advanceTimersByTime(2000) })
    feed(ids.map((id) => term(id, 'implementando')))
    feed(ids.map((id) => term(id, 'concluido')))
    act(() => { vi.advanceTimersByTime(500) })
    expect(play).toHaveBeenCalledTimes(2)
  })

  it('aguardando antes de concluido quando chegam juntos, com 300 ms de escalonamento', () => {
    const { feed } = setup()
    feed([term('a', 'implementando'), term('b', 'implementando')])
    feed([term('a', 'concluido'), term('b', 'aguardando')])
    act(() => { vi.advanceTimersByTime(0) })
    expect(play.mock.calls.map((c) => (c as unknown[])[0])).toEqual(['aguardando'])
    act(() => { vi.advanceTimersByTime(299) })
    expect(play).toHaveBeenCalledTimes(1)
    act(() => { vi.advanceTimersByTime(1) })
    expect(play.mock.calls.map((c) => (c as unknown[])[0])).toEqual(['aguardando', 'concluido'])
  })

  it('o primeiro pointerdown ou keydown libera o áudio uma vez e remove os listeners', () => {
    setup()
    expect(unlock).not.toHaveBeenCalled()
    act(() => { window.dispatchEvent(new Event('pointerdown')) })
    act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a' })) })
    act(() => { window.dispatchEvent(new Event('pointerdown')) })
    expect(unlock).toHaveBeenCalledTimes(1)
  })

  it('desmontar cancela os sons agendados', () => {
    const { feed, unmount } = setup()
    feed([term('a', 'implementando'), term('b', 'implementando')])
    feed([term('a', 'concluido'), term('b', 'aguardando')])
    act(() => { vi.advanceTimersByTime(0) })
    play.mockClear()
    unmount()
    act(() => { vi.advanceTimersByTime(2000) })
    expect(play).not.toHaveBeenCalled()
  })
})
