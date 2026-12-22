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
  it('segue o estado dos hooks: aguardando, implementando e concluido', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'aguardando', activity_at: '2026-12-18T10:05:00Z' },
      session: { ...baseSess, turn_started_at: '2026-12-18T10:04:00Z' },
    }).state).toBe('waiting')

    expect(computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'implementando', activity_at: '2026-12-18T10:05:00Z' },
      session: { ...baseSess, turn_started_at: '2026-12-18T10:05:00Z' },
    }).state).toBe('working')

    const done = computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'concluido', activity_at: '2026-12-18T10:05:00Z' },
      session: { ...baseSess, active_s: 42 },
      seenAt: Date.parse('2026-12-18T10:04:00Z'),
    })
    expect(done.state).toBe('done')
    expect(done.completedAt).toBe(Date.parse('2026-12-18T10:05:00Z'))
  })

  it('terminal parado não vira trabalhando por saída do PTY (redesenho, eco da digitação)', () => {
    const now = Date.parse('2026-12-18T10:06:00Z')
    expect(computeTerminalActivity({
      terminal: {
        ...baseTerm, activity: 'concluido', activity_at: '2026-12-18T10:05:00Z',
        last_input_at: '2026-12-18T10:05:55Z', last_output_at: '2026-12-18T10:05:59Z',
      },
      session: { ...baseSess, active_s: 42 },
      seenAt: Date.parse('2026-12-18T10:05:30Z'),
      nowMs: now,
    }).state).toBe('idle')

    // Sem sinal dos hooks e sem turno aberto: a saída recente também não conta.
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, last_input_at: '2026-12-18T10:05:55Z', last_output_at: '2026-12-18T10:05:59Z' },
      nowMs: now,
    }).state).toBe('idle')
  })

  it('concluido já visto não volta a terminou quando outro hook mexe no last_event_at', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'concluido', activity_at: '2026-12-18T10:05:00Z' },
      session: { ...baseSess, active_s: 42, last_event_at: '2026-12-18T10:06:30Z' },
      seenAt: Date.parse('2026-12-18T10:05:30Z'),
    }).state).toBe('idle')
  })

  it('prompt parado no PTY no meio do turno vira aguardando; com o turno concluído, não', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'implementando', activity_at: '2026-12-18T10:05:00Z', waiting_prompt: true },
      session: { ...baseSess, turn_started_at: '2026-12-18T10:05:00Z' },
    }).state).toBe('waiting')

    expect(computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'concluido', activity_at: '2026-12-18T10:05:00Z', waiting_prompt: true },
      session: { ...baseSess, active_s: 42 },
      seenAt: Date.parse('2026-12-18T10:05:30Z'),
    }).state).toBe('idle')
  })

  it('pergunta aberta no card vira aguardando, mas não esconde um agente implementando', () => {
    expect(computeTerminalActivity({ terminal: baseTerm, session: baseSess, openQuestions: 1 }).state).toBe('waiting')
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, activity: 'implementando', activity_at: '2026-12-18T10:05:00Z' },
      session: { ...baseSess, turn_started_at: '2026-12-18T10:05:00Z' },
      openQuestions: 1,
    }).state).toBe('working')
  })

  it('sem sinal dos hooks, usa o turno da sessão e o prompt parado no PTY', () => {
    const turn = { ...baseSess, turn_started_at: '2026-12-18T10:05:50Z' }
    expect(computeTerminalActivity({ terminal: baseTerm, session: turn }).state).toBe('working')
    expect(computeTerminalActivity({ terminal: { ...baseTerm, waiting_prompt: true }, session: turn }).state).toBe('waiting')
    expect(computeTerminalActivity({ terminal: { ...baseTerm, waiting_prompt: true } }).state).toBe('waiting')
  })

  it('agente sem estado por hooks: turno concluído e não visto é terminou; visto, idle', () => {
    const codex = { ...baseTerm, agent: 'codex' }
    const sess = { ...baseSess, active_s: 42, turn_started_at: null, last_event_at: '2026-12-18T10:05:00Z' }
    expect(computeTerminalActivity({ terminal: codex, session: sess, seenAt: Date.parse('2026-12-18T10:04:00Z') }).state).toBe('done')
    expect(computeTerminalActivity({ terminal: codex, session: sess, seenAt: Date.parse('2026-12-18T10:05:30Z') }).state).toBe('idle')
  })

  it('Claude sem sinal (daemon reiniciado ou Esc) não vira terminou pelo last_event_at', () => {
    const sess = { ...baseSess, active_s: 42, turn_started_at: null, last_event_at: '2026-12-18T10:06:30Z' }
    expect(computeTerminalActivity({ terminal: baseTerm, session: sess, seenAt: 0 }).state).toBe('idle')
  })

  it('retorna done para terminal encerrado com código 0 antes de ser visto e ended depois', () => {
    expect(computeTerminalActivity({
      terminal: { ...baseTerm, ended_at: '2026-12-18T10:05:00Z', exit_code: 0 },
      seenAt: 0,
    }).state).toBe('done')

    expect(computeTerminalActivity({
      terminal: { ...baseTerm, ended_at: '2026-12-18T10:05:00Z', exit_code: 0 },
      seenAt: Date.parse('2026-12-18T10:05:10Z'),
    }).state).toBe('ended')
  })

  it('retorna idle quando vivo, sem sinal, sem turno aberto e sem pendências', () => {
    expect(computeTerminalActivity({ terminal: baseTerm, session: baseSess }).state).toBe('idle')
  })
})
