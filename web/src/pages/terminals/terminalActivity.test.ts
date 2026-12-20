import type { TerminalInfo } from '../../api/terminals'
import type { ActiveSession } from '../../api/types'
import { computeTerminalActivity } from './terminalActivity'

const baseTerm: TerminalInfo = {
  id: 't-1',
  card_key: 'NAC-1',
  agent: 'claude',
  origin: 'plataforma',
  title: '',
  dir: '/w/app',
  pid: 100,
  started_at: '2026-12-18T10:00:00Z',
  ended_at: null,
  exit_code: null,
  cols: 80,
  rows: 24,
  clients: 1,
}

const baseSess = {
  id: 's-1',
  agent: 'claude',
  provider_session_id: 'p-1',
  card_id: 1,
  project_id: 1,
  pid: 100,
  cwd: '/w/app',
  branch: 'main',
  git_head: '',
  worktree: '',
  worktree_linked: false,
  model: 'claude',
  transcript_path: '',
  full_capture: true,
  started_at: '2026-12-18T10:00:00Z',
  last_event_at: '2026-12-18T10:05:00Z',
  ended_at: null,
  end_reason: '',
  pid_dead_at: null,
  parent_session_id: '',
  active_s: null,
  turn_started_at: null,
} as unknown as ActiveSession

describe('computeTerminalActivity', () => {
  const now = Date.parse('2026-12-18T10:06:00Z')

  it('retorna waiting quando o PTY detecta prompt interativo ou há pergunta aberta no card', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, waiting_prompt: true },
      session: { ...baseSess, turn_started_at: '2026-12-18T10:05:00Z' },
      nowMs: now,
    }).state).toBe('waiting')

    expect(computeTerminalActivity({
      terminal: baseTerm,
      session: baseSess,
      openQuestions: 1,
      nowMs: now,
    }).state).toBe('waiting')
  })

  it('retorna working quando há turno aberto ou saída recente do PTY', () => {
    expect(computeTerminalActivity({
      terminal: baseTerm,
      session: { ...baseSess, turn_started_at: '2026-12-18T10:05:50Z' },
      nowMs: now,
    }).state).toBe('working')

    expect(computeTerminalActivity({
      terminal: { ...baseTerm, last_input_at: '2026-12-18T10:05:55Z', last_output_at: '2026-12-18T10:05:58Z' },
      nowMs: now,
    }).state).toBe('working')
  })

  it('retorna done quando concluiu um turno e ainda não foi visto; vira idle depois de visto', () => {
    const doneRes = computeTerminalActivity({
      terminal: baseTerm,
      session: { ...baseSess, active_s: 42, turn_started_at: null, last_event_at: '2026-12-18T10:05:00Z' },
      seenAt: Date.parse('2026-12-18T10:04:00Z'),
      nowMs: now,
    })
    expect(doneRes.state).toBe('done')

    const seenRes = computeTerminalActivity({
      terminal: baseTerm,
      session: { ...baseSess, active_s: 42, turn_started_at: null, last_event_at: '2026-12-18T10:05:00Z' },
      seenAt: Date.parse('2026-12-18T10:05:30Z'),
      nowMs: now,
    })
    expect(seenRes.state).toBe('idle')
  })

  it('retorna done para terminal encerrado com código 0 antes de ser visto e ended depois', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, ended_at: '2026-12-18T10:05:00Z', exit_code: 0 },
      seenAt: 0,
      nowMs: now,
    }).state).toBe('done')

    expect(computeTerminalActivity({
      terminal: { ...baseTerm, ended_at: '2026-12-18T10:05:00Z', exit_code: 0 },
      seenAt: Date.parse('2026-12-18T10:05:10Z'),
      nowMs: now,
    }).state).toBe('ended')
  })

  it('retorna idle quando vivo, sem turno aberto e sem saída recente', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, last_output_at: '2026-12-18T10:00:01Z' },
      session: baseSess,
      nowMs: now,
    }).state).toBe('idle')
  })
})
