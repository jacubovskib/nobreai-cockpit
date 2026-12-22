import { isLive, type TerminalInfo } from '../../api/terminals'
import type { ActiveSession } from '../../api/types'
import { activityOf } from './activity'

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
  // nowMs: aceito por compatibilidade; nenhuma regra depende do relógio.
  nowMs?: number
}

export interface ActivityResult {
  state: TerminalActivity
  // completedAt: instante (ms) do último término detectado (para comparar com seenAt).
  completedAt: number
}

// computeTerminalActivity determina o estado visual de atenção do terminal.
// A fonte é o estado que os hooks do agente entregam ao daemon (activity e
// activity_at), o mesmo que toca o som: ele só muda quando o agente muda.
// A saída do PTY não conta como trabalho: redesenho da tela, eco da digitação
// e ajuste de tamanho também escrevem no PTY com o agente parado.
//   waiting -> o agente pediu permissão/resposta, ou há pergunta aberta no card
//   working -> o agente está no meio de um turno
//   done    -> terminou um turno (ou encerrou com código 0) e ainda não foi visto
//   idle    -> vivo e parado, sem pendências
//   ended   -> encerrado e já visto (ou com erro/interrompido)
// Sem sinal dos hooks (agente que não os envia, ou daemon recém-reiniciado),
// valem o turno aberto da sessão e o prompt parado no PTY.
export function computeTerminalActivity({
  terminal,
  session,
  openQuestions = 0,
  seenAt = 0,
}: ActivityInput): ActivityResult {
  if (!isLive(terminal)) {
    const endedAt = parseMs(terminal.ended_at)
    if (terminal.exit_code === 0 && endedAt > 0 && endedAt > seenAt) {
      return { state: 'done', completedAt: endedAt }
    }
    return { state: 'ended', completedAt: endedAt }
  }

  const hook = activityOf(terminal)
  if (hook === 'aguardando') return { state: 'waiting', completedAt: 0 }
  if (hook === 'implementando') return { state: 'working', completedAt: 0 }

  if (hook === undefined) {
    if (terminal.waiting_prompt) return { state: 'waiting', completedAt: 0 }
    if (session?.turn_started_at) return { state: 'working', completedAt: 0 }
  }

  // Pergunta aberta no card: aguardando, mas sem esconder um agente trabalhando.
  if (openQuestions > 0) return { state: 'waiting', completedAt: 0 }

  // Terminou: concluiu um turno e o usuário ainda não viu o resultado.
  let doneAt = 0
  if (hook === 'concluido') doneAt = parseMs(terminal.activity_at)
  else if (session && session.active_s != null) doneAt = parseMs(session.last_event_at)
  if (doneAt > seenAt) return { state: 'done', completedAt: doneAt }

  return { state: 'idle', completedAt: 0 }
}
