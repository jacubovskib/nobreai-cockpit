import { useQuery } from '@tanstack/react-query'
import { del, get } from './client'

// Espelha pty.Info do daemon (snake_case).
export interface TerminalInfo {
  id: string
  card_key: string
  agent: string
  origin: string
  title: string
  // dir: diretório do processo; o projeto sai dele (projectForPath).
  dir?: string
  pid: number
  started_at: string
  ended_at: string | null
  exit_code: number | null
  cols: number
  rows: number
  clients: number
  // end_reason: 'agent' | 'killed' | 'daemon' depois do fim.
  end_reason?: string
  // account: conta do Claude com que o terminal abriu (ausente fora do Claude
  // ou em terminal de antes do daemon reiniciar).
  account?: string
  // activity: estado do agente (ausente = sem sinal); activity_at: quando mudou.
  activity?: Activity
  activity_at?: string
  // Sinais de atividade em tempo real do PTY.
  last_output_at?: string | null
  last_input_at?: string | null
  waiting_prompt?: boolean
}

// Estado de um terminal com agente. O daemon pode mandar um valor que esta UI
// não conhece: activityOf o trata como sem sinal.
export type Activity = 'implementando' | 'aguardando' | 'concluido'

export const isLive = (t: TerminalInfo) => !t.ended_at

export const useTerminals = (refetchInterval: number | false = false) =>
  useQuery({ queryKey: ['terminals'], queryFn: () => get<TerminalInfo[]>('/api/terminals'), retry: false, refetchInterval })

// customTitle: o título que o usuário deu; o automático (card ou agente) vira ''.
export const customTitle = (t: TerminalInfo): string =>
  t.title && t.title !== t.card_key && t.title !== t.agent ? t.title : ''

// removeTerminal: encerra (se vivo) e tira o terminal da lista.
export const removeTerminal = (id: string) => del<void>(`/api/terminals/${encodeURIComponent(id)}?remove=1`)

const startedMs = (t: TerminalInfo) => Date.parse(t.started_at) || 0

// forCard: terminais do card, mais novo primeiro.
export const forCard = (list: TerminalInfo[] | undefined, key: string) =>
  (list ?? []).filter((t) => t.card_key === key).sort((a, b) => startedMs(b) - startedMs(a))

// wsUrl monta ws(s)://host/api/terminals/{id}/ws a partir de window.location.
// batch pede ao daemon a saída agrupada em janelas de 100 ms (só para quem
// assiste: quem digita quer o eco na hora).
export function wsUrl(id: string, readonly: boolean, loc: Pick<Location, 'protocol' | 'host'> = window.location, batch = false) {
  const proto = loc.protocol === 'https:' ? 'wss:' : 'ws:'
  const q = [readonly && 'readonly=1', batch && 'batch=1'].filter(Boolean).join('&')
  return `${proto}//${loc.host}/api/terminals/${encodeURIComponent(id)}/ws${q ? `?${q}` : ''}`
}
