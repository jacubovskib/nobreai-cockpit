import { beforeEach, describe, expect, it } from 'vitest'
import type { TerminalInfo } from '../../api/terminals'
import { activityOf, isSeen, markSeen, resetSeen } from './activity'

const term = (o: Partial<TerminalInfo> = {}): TerminalInfo => ({
  id: 't1', card_key: 'NAC-7', agent: 'claude', origin: 'cockpit', title: '', pid: 1,
  started_at: '2026-12-09T10:00:00Z', ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 1, ...o,
})

beforeEach(() => resetSeen())

describe('activityOf', () => {
  it('devolve o estado conhecido de terminal vivo', () => {
    expect(activityOf(term({ activity: 'aguardando' }))).toBe('aguardando')
    expect(activityOf(term({ activity: 'implementando' }))).toBe('implementando')
    expect(activityOf(term({ activity: 'concluido' }))).toBe('concluido')
  })
  it('sem sinal, encerrado ou valor desconhecido de um daemon mais novo não tem estado', () => {
    expect(activityOf(term())).toBeUndefined()
    expect(activityOf(term({ activity: 'concluido', ended_at: '2026-12-09T11:00:00Z' }))).toBeUndefined()
    expect(activityOf(term({ activity: 'dormindo' as never }))).toBeUndefined()
  })
})

describe('isSeen', () => {
  const t = term({ activity: 'concluido', activity_at: '2026-12-09T12:00:00Z' })
  const at = Date.parse('2026-12-09T12:00:00Z')
  it('só depois de markSeen em ou depois de activity_at', () => {
    expect(isSeen(t)).toBe(false)
    markSeen('t1', at - 1)
    expect(isSeen(t)).toBe(false)
    markSeen('t1', at)
    expect(isSeen(t)).toBe(true)
  })
  it('uma mudança mais nova volta a não visto', () => {
    markSeen('t1', at + 5000)
    expect(isSeen(t)).toBe(true)
    expect(isSeen(term({ activity: 'concluido', activity_at: '2026-12-09T12:10:00Z' }))).toBe(false)
  })
  it('markSeen de um id não vale para outro', () => {
    markSeen('t2', at + 1)
    expect(isSeen(t)).toBe(false)
  })
})
