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
  // Áreas em nome das quais a pessoa decide um gate do orquestrador.
  approval_roles?: ApprovalRole[]
}

export type ApprovalRole = 'negocio' | 'produto' | 'tecnologia'

export interface GateDecision {
  id: number
  role: ApprovalRole
  action: 'approve' | 'adjust'
  comment: string
  member_id: number
  member_name: string
  decided_at: string
  delivered: boolean
  outcome: '' | 'applied' | 'stale'
}

// Decisão que uma execução do orquestrador espera. missing = pending menos as já decididas aqui.
export interface Gate {
  id: number
  card_key: string
  card_title: string
  run_id: number
  step: string
  title: string
  version: number
  digest: string
  roles: ApprovalRole[]
  pending: ApprovalRole[]
  missing: ApprovalRole[]
  summary: string
  decisions: GateDecision[]
  created_at: string
  updated_at: string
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
  created_origin?: string // web, mcp, markdown, terminal ou sync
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
  story_key?: string // chave do item ligado; vazio = nenhum
  local_key?: string // chave do card no dispositivo dono; vazio = card da web
  owner_member_id?: number | null // membro do dispositivo dono; ausente = card da web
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
  asked_at: string | null // hora local da pergunta; null vale created_at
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
  // Campos completos (GET /api/sprint e história).
  scrum_master_id?: number | null; ai_budget_usd?: number | null
  started_at?: string | null; ended_at?: string | null
  committed_points?: number | null; committed_unestimated?: number | null; delivered_points?: number | null
  created_at?: string; created_by?: number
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

// Custo já filtrado pelo servidor: restrito vem com cost_usd null.
export interface CostView { cost_usd: number | null; cost_restricted: boolean; partial?: boolean }

export type SignalKind = 'aceito' | 'ao_vivo' | 'sem_noticia' | 'aguardando_aceite' | 'pausado' | 'atribuida' | 'aberto'
export interface Signal {
  kind: SignalKind
  dot: 'cinza' | 'verde' | 'amarela'
  local_key?: string
  member_id?: number // quem aceitou, PO, responsável ou criador
  since?: string
  reason?: string // motivo da pausa ou "sessão encerrada"
  origin?: string // só em "aberto": rótulo da origem ("Web do time", "Claude · MCP"…)
}

export type ProductState = 'a_fazer' | 'em_andamento' | 'revisao' | 'concluido'

export interface SprintBoardItem {
  key: string
  title: string
  type: CardType
  points: number | null
  epic_key: string
  epic_title: string
  epic_color: string
  assignee_id: number | null
  state: ProductState
  signal: Signal
  agent: string
  cost: CostView
  product_questions: number
}

export interface SprintBoard {
  sprint: Sprint
  team_name: string
  days: number
  days_kind: 'faltam' | 'ultimo_dia' | 'passou'
  summary: {
    accepted_points: number; scope_points: number; review_points: number; unestimated: number
    cost: CostView; unshared_sessions: number; budget_usd: number | null
  }
  attention: { product_questions: number; stale_cards: number; stale_max_s: number | null }
  items: SprintBoardItem[]
  planned: Sprint | null
}

export interface PlanTask { n: number; title: string; status: 'a_fazer' | 'em_andamento' | 'em_revisao' | 'concluida' }
export interface Plan { done: number; total: number; risk?: string; tasks: PlanTask[] }

// Card de implementação da história (Card achatado + status).
export interface ImplView extends Card {
  status: 'ao_vivo' | 'sem_noticia' | 'pausado' | 'revisao' | 'concluido' | 'backlog_do_dev' | 'em_andamento'
  plan: Plan | null
  sessions: number
}

export interface ActivityEvent {
  at: string
  // story_created não vem do servidor: a web monta do item (storyCreatedEvent).
  kind: 'change' | 'question' | 'answer' | 'impl_created' | 'story_created'
  card_key: string
  local_key: string
  member_id: number | null
  agent: string
  field: string
  old: string
  new: string
  origin: string
  text: string
  addressed_to?: 'product' | 'dev' // só em question
}

export interface Effort {
  cost: CostView
  duration_s: number
  active_s: number | null
  tokens: number | null
  tokens_restricted: boolean
  tokens_partial?: boolean
}

export interface StoryView {
  item: Card
  state: ProductState
  sprint: Sprint | null
  criteria: Criterion[]
  impl: ImplView[]
  questions: Question[]
  activity: ActivityEvent[]
  effort: Effort
  markdown: string
  package: string
}

export interface ChatMessage {
  role: 'user' | 'assistant'
  content: string
}

export interface ChatDraft {
  title: string
  goal: string
  done_when: string
  type: 'historia' | 'bug' | 'tarefa'
  criteria: string[]
}

export interface ChatResponse {
  reply: string
  draft?: ChatDraft
  agent?: string
}

export interface CardTriage {
  id: number
  card_id: number
  card_key: string
  card_title: string
  project_id: number | null
  project_name: string
  assignee_id: number
  assignee_name: string
  status: 'pending' | 'summarizing' | 'done' | 'error'
  summary: string
  error: string
  requested_by: number
  requested_by_name: string
  requested_at: string
  started_at: string | null
  completed_at: string | null
  seen_by_product_at: string | null
}

// Limites de texto aplicados pelo servidor.
export const LIMITS = { title: 200, long: 4000, question: 2000 }

// Caixa de entrada do membro (GET /api/inbox).
export type InboxKind =
  | 'card_assigned' | 'card_unassigned' | 'card_canceled' | 'scope_changed'
  | 'question_to_dev' | 'question_answered' | 'question_to_product'
  | 'ready_for_review' | 'blocked' | 'triage_done' | 'triage_error'

export interface InboxItem {
  id: number
  seq: number
  kind: InboxKind
  card_key: string
  title: string
  created_at: string
  read_at: string | null
}

export const INBOX_TEXT: Record<InboxKind, string> = {
  card_assigned: 'Card atribuído a você',
  card_unassigned: 'Você deixou de ser o responsável',
  card_canceled: 'Card cancelado',
  scope_changed: 'Escopo alterado',
  question_to_dev: 'Pergunta para o dev',
  question_answered: 'Pergunta respondida',
  question_to_product: 'Pergunta para o produto',
  ready_for_review: 'Pronto para revisão',
  blocked: 'Card bloqueado',
  triage_done: 'Resumo da triagem pronto',
  triage_error: 'Erro na triagem',
}

// Convite pendente (GET /api/invites); o link só aparece na criação.
export interface PendingInvite {
  id: number
  email: string
  role: string
  created_at: string
  expires_at: string
}
