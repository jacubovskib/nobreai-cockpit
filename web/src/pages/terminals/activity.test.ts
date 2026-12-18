import { describe, expect, it } from 'vitest'
import type { TerminalInfo } from '../../api/terminals'
import { activityOf } from './activity'

const term = (o: Partial<TerminalInfo> = {}): TerminalInfo => ({
  id: 't1', card_key: 'NAC-7', agent: 'claude', origin: 'cockpit', title: '', pid: 1,
  started_at: '2026-12-09T10:00:00Z', ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 1, ...o,
})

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
