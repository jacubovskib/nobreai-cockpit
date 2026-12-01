// Tipos da API do servidor do time (internal/team/store).
export type Column = 'backlog' | 'em_andamento' | 'pausado' | 'revisao' | 'concluido'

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

export interface DevFields {
  where_stopped: string
  how_to_test: string
  branch: string
  decisions: unknown[]
  files: unknown[]
  todos: unknown[]
  sessions: unknown[]
  cost_usd: number | null
  last_seen: string | null
}

export interface Card {
  id: number
  key: string
  project_id: number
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
  dev: DevFields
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

export interface CardDetail {
  card: Card
  questions: Question[]
  changes: Change[]
  members_by_id: Record<string, Member>
}

// Limites de texto aplicados pelo servidor.
export const LIMITS = { title: 200, long: 4000, question: 2000 }
