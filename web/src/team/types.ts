// Tipos da API do servidor do time (internal/team/store).
export type Column = 'backlog' | 'em_andamento' | 'pausado' | 'revisao' | 'concluido'

export type CardType = 'epico' | 'historia' | 'tarefa' | 'bug'
export type Priority = 'mais_alta' | 'alta' | 'media' | 'baixa' | 'mais_baixa'
export interface Child { key: string; title: string; column: Column; points: number | null }

export const COLUMNS: { id: Column; label: string; dot: string }[] = [
  { id: 'backlog', label: 'Backlog', dot: 'var(--text-2)' },
  { id: 'em_andamento', label: 'Em andamento', dot: 'var(--claude)' },
  { id: 'pausado', label: 'Pausado / Handoff', dot: 'var(--warn)' },
  { id: 'revisao', label: 'Revisão', dot: 'var(--review)' },
  { id: 'concluido', label: 'Concluído', dot: 'var(--ok)' },
]

export interface Member {
  id: number
  email: string
  name: string
  role: 'admin' | 'membro'
  created_at: string
  removed_at: string | null
}

export type Action = 'planejar_sprint' | 'editar_sprint' | 'iniciar_sprint' | 'encerrar_sprint' | 'editar_backlog'
  | 'editar_criterios' | 'marcar_criterio' | 'estimar' | 'pedir_estimativa' | 'aceitar' | 'devolver' | 'reabrir'
  | 'cancelar' | 'editar_epico' | 'editar_marcos' | 'configurar_time'
export interface Me extends Member { can: Action[] }

export interface Project {
  id: number
  name: string
  repo_url: string
  created_at: string
}

export interface Field {
  value: string
  updated_at: string
  updated_by: number
  origin: string
}

// Itens do retrato do dev (internal/team/syncproto); custo e tokens nulos = não compartilhado.
export interface DevDecision { what: string; why: string; at: string }
export interface DevFile { path: string; lines: string; why: string }
export interface DevTodo { text: string; done: boolean }
export interface DevSession {
  agent: string
  model: string
  started_at: string
  ended_at: string | null
  duration_s: number
  input: number | null
  output: number | null
  cache_read: number | null
  cache_write: number | null
  cost_usd: number | null
  cost_restricted: boolean
}

export interface DevFields {
  where_stopped: string
  where_stopped_at: string | null
  how_to_test: string
  branch: string
  pause_reason: string
  blocked_by: string
  handoff_incomplete: boolean
  decisions: DevDecision[]
  files: DevFile[]
  todos: DevTodo[]
  sessions: DevSession[]
  cost_usd: number | null
  cost_restricted: boolean
  last_seen: string | null
}

// Dispositivo (Cockpit local de um membro) ligado ao servidor do time.
export interface Device {
  id: number
  member_id: number
  member_name: string
  name: string
  created_at: string
  last_seen_at: string | null
  revoked_at: string | null
}

export interface Card {
  id: number
  key: string
  project_id: number | null
  title: Field
  goal: Field
  done_when: Field
  assignee_id: number | null
  assigned_by: number | null
  assigned_at: string | null
  column: Column
  created_by: number
  created_at: string
  canceled_at: string | null
  // Classificação (NAC-88): nos cards do dispositivo vem do dev.
  type: CardType
  parent_id: number | null
  parent_key: string
  priority: Priority
  points: number | null
  labels: string[]
  // Camada Scrum (NAC-53): item de produto no backlog.
  backlog_at?: string | null
  backlog_by?: number | null
  backlog_rank?: number | null
  story_id?: number | null
  accepted_at?: string | null
  accepted_by?: number | null
  created_via?: string
  epic_color?: string
  target_sprint?: number | null
  is_item?: boolean
  children?: Child[]
  dev: DevFields
  // Sincronização com o Cockpit do dev (plano 2a).
  synced?: boolean
  live?: boolean
  sync_stopped_at?: string | null
  // Perguntas sem resposta (listagem e detalhe do card).
  open_questions?: number
  open_questions_for_product?: number
}

export interface Question {
  id: number
  card_id: number
  author_id: number
  text: string
  origin: string
  asked_by_side: 'product' | 'dev'
  addressed_to: 'product' | 'dev'
  created_at: string
  answer: string
  answered_by: number | null
  answered_at: string | null
  answer_origin: string
  from_device?: boolean
}

export interface Change {
  id: number
  card_id: number
  member_id: number
  field: string
  old: string
  new: string
  origin: string
  at: string
}

export interface Criterion {
  id: number
  pos: number
  text: string
  checked_at: string | null
  checked_by: number | null
  checked_origin: string
  note: string
}

export interface Sprint {
  id: number; number: number; name: string; goal?: string; state: 'planejado' | 'ativo' | 'encerrado'
  start_date?: string; end_date?: string
}

export interface ReadyState {
  ready: boolean
  text: string
  tone: 'verde' | 'cinza' | 'amarela'
  checks: { label: string; ok: boolean }[]
}

// Linha do Backlog (GET /api/backlog).
export interface BacklogRow {
  key: string
  type: CardType
  title: string
  goal: string
  epic: { key: string; title: string; color: string } | null
  points: number | null
  assignee_id: number | null
  project_id: number | null
  ready: ReadyState
  created_by: number
  created_origin: string
  created_via: string
  backlog_by: number | null
  owner_name: string
}

export interface BacklogView {
  planned: { sprint: Sprint; items: BacklogRow[] } | null
  active: { number: number } | null
  backlog: BacklogRow[]
  summary: { count: number; points: number; ready: number }
  origins: string[]
  velocity: number | null
}

export interface CardDetail {
  card: Card
  criteria?: Criterion[]
  questions: Question[]
  changes: Change[]
  members_by_id: Record<string, Member>
}

// Limites de texto aplicados pelo servidor.
export const LIMITS = { title: 200, long: 4000, question: 2000 }
