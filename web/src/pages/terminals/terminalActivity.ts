import { isLive, type TerminalInfo } from '../../api/terminals'
import type { ActiveSession } from '../../api/types'

export type TerminalActivity = 'waiting' | 'working' | 'done' | 'idle' | 'ended'

export interface ActivityMeta {
  label: string
  shortLabel: string
  color: string
  bg: string
  border: string
  priority: number
}

export const ACTIVITY_META: Record<TerminalActivity, ActivityMeta> = {
  waiting: {
    label: 'Aguardando resposta',
    shortLabel: 'Aguardando',
    color: '#F59E0B',
    bg: 'rgba(245, 158, 11, 0.16)',
    border: 'rgba(245, 158, 11, 0.55)',
    priority: 0,
  },
  working: {
    label: 'Trabalhando',
    shortLabel: 'Trabalhando',
    color: '#38BDF8',
    bg: 'rgba(56, 189, 248, 0.14)',
    border: 'rgba(56, 189, 248, 0.45)',
    priority: 1,
  },
  done: {
    label: 'Terminou',
    shortLabel: 'Terminou',
    color: '#22C55E',
    bg: 'rgba(34, 197, 94, 0.15)',
    border: 'rgba(34, 197, 94, 0.50)',
    priority: 2,
  },
  idle: {
    label: 'Idle',
    shortLabel: 'Idle',
    color: '#8B949E',
    bg: 'rgba(139, 148, 158, 0.10)',
    border: 'rgba(139, 148, 158, 0.24)',
    priority: 3,
  },
  ended: {
    label: 'Encerrado',
    shortLabel: 'Encerrado',
    color: '#6E7681',
    bg: 'rgba(110, 118, 129, 0.10)',
    border: 'rgba(110, 118, 129, 0.22)',
    priority: 4,
  },
}

const RECENT_OUTPUT_MS = 4000

function parseMs(iso?: string | null): number {
  if (!iso) return 0
  const ms = Date.parse(iso)
  return Number.isFinite(ms) ? ms : 0
}

export interface ActivityInput {
  terminal: TerminalInfo
  session?: ActiveSession
  openQuestions?: number
  // seenAt: timestamp (ms) da última vez em que o usuário focou/abriu este terminal.
  seenAt?: number
  nowMs?: number
}

export interface ActivityResult {
  state: TerminalActivity
  // completedAt: instante (ms) do último término detectado (para comparar com seenAt).
  completedAt: number
}

// computeTerminalActivity determina o estado visual de atenção do terminal:
//   waiting -> aguardando aprovação/resposta do usuário (prioridade máxima)
//   working -> turno aberto ou saída recente do PTY
//   done    -> terminou um turno (ou encerrou com código 0) e ainda não foi visto
//   idle    -> vivo e parado, sem pendências
//   ended   -> encerrado e já visto (ou com erro/interrompido)
export function computeTerminalActivity({
  terminal,
  session,
  openQuestions = 0,
  seenAt = 0,
  nowMs = Date.now(),
}: ActivityInput): ActivityResult {
  if (!isLive(terminal)) {
    const endedAt = parseMs(terminal.ended_at)
    if (terminal.exit_code === 0 && endedAt > 0 && endedAt > seenAt) {
      return { state: 'done', completedAt: endedAt }
    }
    return { state: 'ended', completedAt: endedAt }
  }

  // 1) Aguardando resposta: prompt interativo parado no PTY ou pergunta aberta no card.
  if (terminal.waiting_prompt || openQuestions > 0) {
    return { state: 'waiting', completedAt: 0 }
  }

  // 2) Trabalhando: turno aberto nos hooks ou saída recente no PTY (após input/startup).
  if (session?.turn_started_at) {
    return { state: 'working', completedAt: 0 }
  }
  const lastOut = parseMs(terminal.last_output_at)
  const lastIn = parseMs(terminal.last_input_at)
  const started = parseMs(terminal.started_at)
  if (lastOut > 0 && nowMs - lastOut <= RECENT_OUTPUT_MS && (lastIn > 0 || lastOut - started > 2000)) {
    return { state: 'working', completedAt: 0 }
  }

  // 3) Terminou: já concluiu pelo menos um turno e o usuário ainda não viu o resultado.
  if (session && session.active_s != null && !session.turn_started_at) {
    const doneAt = parseMs(session.last_event_at) || lastOut
    if (doneAt > seenAt) {
      return { state: 'done', completedAt: doneAt }
    }
  }

  // 4) Idle: vivo e em espera.
  return { state: 'idle', completedAt: 0 }
}
