// Espelha os JSON da API do nobred (snake_case, como o Go emite).
// Datas chegam como string RFC3339.

export type Column = 'backlog' | 'em_andamento' | 'pausado' | 'revisao' | 'concluido'

export type Signal = '' | 'parado' | 'aguardando_revisao' | 'aguardando_voce' | 'bloqueado' | 'pronto_para_retomar'

export type CardType = 'epico' | 'historia' | 'tarefa' | 'bug'
export type Priority = 'mais_alta' | 'alta' | 'media' | 'baixa' | 'mais_baixa'

export interface Health { ok: boolean; version: string }

export interface Company {
  id: number
  name: string
  color: string
  allowed_providers: string[]
  claude_accounts: string[]
  claude_account: string // legado: o primeiro de claude_accounts
  created_at: string
  // active_claude_account: a conta da lista em uso agora (só em GET /api/companies;
  // ausente quando a empresa não tem lista de contas).
  active_claude_account?: string
}

export interface Project { id: number; name: string; path: string; capture: boolean; base_branch: string; parent_id: number | null; company_id?: number | null; kind: 'repo' | 'group' }

export interface Card {
  id: number
  key: string
  title: string
  goal: string
  done_when: string
  where_stopped: string
  where_stopped_at: string | null
  how_to_test: string
  branch: string
  branch_head: string
  branch_diverged: boolean
  branch_merged_at: string | null
  // pause_reason: 'limite de custo' quando o limite pausou o card; blocked_by: chave do card bloqueador.
  pause_reason: string
  handoff_incomplete: boolean
  blocked_by: string
  project_id: number
  column: Column
  type: CardType
  parent_id: number | null
  priority: Priority
  points: number | null
  labels: string[]
  assignee?: string
  due_at?: string
  pm_summary?: string
  pm_summary_at?: string | null
  // archived_at: quando o card foi arquivado; null no card ativo.
  archived_at: string | null
  created_at: string
  updated_at: string
}

export interface Session {
  id: string
  agent: string
  provider_session_id: string
  card_id: number | null
  project_id: number | null
  pid: number
  cwd: string
  branch: string
  git_head: string
  // worktree: topo do worktree git do cwd ('' fora de repositório);
  // worktree_linked: worktree ligado (git worktree add), não o principal.
  worktree: string
  worktree_linked: boolean
  model: string
  transcript_path: string
  full_capture: boolean
  started_at: string
  last_event_at: string
  ended_at: string | null
  end_reason: string
  pid_dead_at: string | null
  // parent_session_id: vazio na principal; na filha (segunda janela), o id da principal.
  parent_session_id: string
  active_s?: number | null
  turn_started_at?: string | null
}

export interface DomainEvent {
  id: number
  session_id: string
  card_id: number | null
  kind: string
  data: unknown
  at: string
}

// GET /api/events?kind=prompt
export interface PromptEvent extends DomainEvent { agent: string; card_key: string }

// GET /api/prompts/history
export interface PromptHistoryPage {
  items: PromptEvent[]
  total: number
  limit: number
  offset: number
}

export interface Decision { id: number; card_id: number; what: string; why: string; session_id: string; at: string }
export interface EssentialFile { id: number; card_id: number; path: string; lines: string; why: string }
export interface Todo { id: number; card_id: number; text: string; done: boolean; session_id: string }
export interface Question { id: number; card_id: number; text: string; answer: string; session_id: string }

export type TaskStatus = 'a_fazer' | 'em_andamento' | 'em_revisao' | 'concluida'
export interface PlanTask { n: number; title: string; status: TaskStatus; session_id: string; updated_at: string }
export interface Plan { path: string; tasks: PlanTask[] }

export interface Content {
  decisions: Decision[]
  files: EssentialFile[]
  todos: Todo[]
  questions: Question[]
  plan: Plan | null
}

export interface Prompt {
  id: number
  name: string
  slug: string
  tag: string
  description: string
  body: string
  agents: string[]
  project_id: number | null
  is_default_handoff: boolean
  uses: number
  last_used_at: string | null
}

// Preço por milhão de tokens (USD). Cache null = desconhecido (uso com cache
// fica "sem preço"); 0 = grátis.
export interface Price {
  model: string
  input_per_m: number
  output_per_m: number
  cache_write_per_m: number | null
  cache_read_per_m: number | null
}

export interface Limit {
  agent: string
  daily_usd: number
  card_usd: number
  warn_pct: number
  action: 'pause' | 'warn'
}

export interface Settings {
  orchestration?: boolean
  rules: Record<string, boolean>
  where_stopped_ttl_min: number
  grace_min: number
  reminder_edit_threshold: number
  launch_mode: string
  account_switch_pct: number
  terminal_cmd: string[]
  currency: 'USD' | 'BRL' | string
  brl_rate: number
  incomplete_action: 'ask_agent' | 'mark' | string
  plan_warn_pct: number
  demo: boolean
  agent_creates_cards: boolean
  inject_paused_cards: boolean
  memory_budget_tokens: number
  context_warn_pcts: number[]
  big_output_tokens: number
  big_output_max: number
  agent_context_warnings: boolean
  model_windows: Record<string, number>
  plan_patterns: string[]
  // Second Brain: quem responde (auto, claude ou kiro), o intervalo entre as
  // atualizações da curadoria (15 a 1440 min), o máximo de páginas (até
  // 20000), a ida ao Confluence, o modelo ("" = padrão) e o limite por
  // pergunta em US$ (só no Claude Code). Opcionais: um daemon anterior ao
  // Second Brain não os manda, e a tela usa os padrões do servidor.
  knowledge_agent?: 'auto' | 'claude' | 'kiro' | string
  knowledge_sweep_minutes?: number
  knowledge_max_pages?: number
  knowledge_go_to_source?: boolean
  knowledge_model?: string
  knowledge_max_usd?: number
  // Som dos terminais: liga geral, volume (0 a 100) e um interruptor por
  // estado. Opcionais: um daemon anterior não os manda, e a tela usa os
  // padrões (som ligado, volume 60, só aguardando e concluído).
  terminal_sound?: boolean
  terminal_sound_volume?: number
  terminal_sound_working?: boolean
  terminal_sound_waiting?: boolean
  terminal_sound_done?: boolean
}

// GET /api/sessions/{id}/context
export interface ContextLive {
  tokens: number
  model: string
  window_tokens: number
  window_estimated: boolean
  pct: number
  // pct_only: o agente informa só a % (sem tokens nem janela).
  pct_only?: boolean
  growth_per_turn: number
  turns_to_limit: number
  at_limit: boolean
  turns_since_compact: number
  compactions: number
  cache_hit_pct: number
  recent_rewrite: { tokens: number; at: string } | null
  ttl: string
  idle_sec: number
  idle_over_ttl: boolean
  top_outputs: { tool: string; key: string; tokens: number; at: string }[]
}

// GET /api/context/live (item)
export interface LiveContextSummary {
  id: string
  card_key: string
  card_title: string
  tokens: number
  window_tokens: number
  pct: number
  over80: boolean
  pct_only?: boolean
  rewrite: boolean
  idle_over_ttl: boolean
}

export interface ReadinessItem { rule: string; label: string; ok: boolean }
export interface ReadinessResult { items: ReadinessItem[]; met: number; total: number; ready: boolean }

export interface Total {
  key: string
  agent: string
  day: string
  sessions: number
  input: number
  output: number
  cache_write: number
  cache_read: number
  cost_usd: number
  // credits: gasto em créditos (Kiro); nunca somado ao cost_usd.
  credits: number
  unpriced: boolean
}

// effective_project_id: o projeto do card da sessão; sem card, o da própria sessão.
export interface SessionWithUsage extends Session { usage: Total; unpriced: boolean; effective_project_id: number | null }

export interface TouchedFile { path: string; kind: 'editado' | 'lido' | string; count: number; last_at: string }

// GET /api/cards (item do board)
export interface TeamStatus {
  connected: boolean
  revoked: boolean
  url: string
  member: { id: number; name: string; email: string } | null
  last_contact: string | null
  last_error: string
  pending: number
  failing: number
  // Cards recusados de vez pelo servidor do time e o motivo de um deles.
  rejected?: number
  rejected_reason?: string
  // Algum logout ainda não chegou ao servidor do time (o nobred tenta de novo).
  pending_logout?: boolean
  login: { user_code: string; verify_url: string; state: string; expires_at: string } | null
}
export interface TeamLink { project_id: number; team_project_id: number; team_project_name: string; repo_url: string; linked_at: string }
export interface TeamInfo { status: TeamStatus; links: TeamLink[] | null; share_cost: boolean }

export interface CardSummary extends Card {
  // team_key: a chave do card no servidor do time, quando já subiu.
  team_key?: string
  agent: string
  session_count: number
  // live: sessão viva (não encerrada e com processo existindo) é dona do card.
  live: boolean
  // pid_dead_at: sem sessão viva, quando o processo da sessão dona sumiu (carência).
  pid_dead_at: string | null
  // manual: em andamento por uma pessoa, sem sessão aberta ligada ao card.
  manual: boolean
  last_activity_at: string | null
  totals: Total
  readiness: ReadinessResult
  // signal: parado (em andamento/pausado) ou aguardando_revisao, após 24 h sem atividade;
  // aguardando_voce, bloqueado e pronto_para_retomar vêm do card pausado.
  signal: Signal
  signal_since: string | null
  plan: Plan | null
  // Hierarquia: parent_key vazio sem pai; children só em épico (total e concluídas);
  // tree_totals = o épico mais as filhas.
  parent_key: string
  parent_title: string
  children: { total: number; done: number } | null
  children_totals: Total | null
  tree_totals: Total | null
  // waiting_on_you: o card espera uma ação sua; waiting_reason diz qual.
  waiting_on_you: boolean
  waiting_reason: string
}

// GET /api/cards/{key}
export interface CardDetail extends Card {
  team_key?: string
  content: Content
  // sessions: as ligadas ao card e as que deixaram uso/eventos nele, cada uma
  // com o uso daquele card.
  sessions: SessionWithUsage[]
  readiness: ReadinessResult
  totals: Total
  live: Session | null
  manual: boolean
  touched_files: TouchedFile[]
  parent_key: string
  parent_title: string
  children: { total: number; done: number } | null
  children_totals: Total | null
  tree_totals: Total | null
  // child_cards: filhas do épico; [] para épico sem filhas, null para os demais.
  child_cards: CardSummary[] | null
}

// Sessão não encerrada; com pid_dead_at o processo já sumiu (não é viva).
export interface ActiveSession extends Session {
  effective_project_id: number | null
  card: Card | null
  last_activity: string
  session_usage: Total
  card_totals: Total
  readiness: ReadinessResult | null
}

export interface AgentSpend {
  agent: string
  spent_usd: number
  daily_usd: number
  pct: number
  warn_pct: number
  action: 'pause' | 'warn' | ''
  unpriced: boolean
  // credits: gasto de hoje em créditos, ao lado do US$ (nunca somado).
  credits: number
}

export interface TodayTotals {
  active_agents: number
  cards_in_progress: number
  cards_without_live_session: number
  cards_manual: number
  cost_usd: number
  cost_unpriced: boolean
  credits: number
  daily_limit_usd: number
  tokens_input: number
  tokens_output: number
  tokens_cache_write: number
  tokens_cache_read: number
  per_agent: AgentSpend[]
}

export interface Alert {
  kind: 'stale' | 'limit_warn' | 'incomplete' | 'unpriced' | 'plan_limit' | 'account_switch' | 'account_switch_off' | 'integration' | string
  card_key: string
  agent: string
  account?: string
  text: string
  // Só plan_limit e account_switch_off: quando a janela reinicia (o alerta some depois disso).
  resets_at?: string | null
  // Só kind 'integration': item da integração e a ação oferecida.
  integration?: IntegrationAlert
}

export type IntegrationAction = 'reinstall' | 'statusline' | 'rtk' | 'restart' | 'make_install' | 'config'
export interface IntegrationAlert { key: string; text: string; action: IntegrationAction | string; again: boolean }

// GET /api/config-log
export interface ConfigLogEntry { id: number; at: string; kind: string; data: Record<string, unknown> }

export interface YesterdayCard {
  key: string
  title: string
  column: Column
  project_id: number
  where_stopped?: string
  tasks_done?: number
  tasks_total?: number
  todos_open?: number
  cost_usd: number
  credits?: number
  unpriced?: boolean
}

export interface ModelSpend {
  model: string
  agent: string
  cost_usd: number
  credits?: number
  unpriced?: boolean
  input: number
  output: number
  cache_write: number
  cache_read: number
}

export interface YesterdaySummary {
  date: string
  implemented: YesterdayCard[]
  to_continue: YesterdayCard[]
  by_model: ModelSpend[]
  cost_usd: number
  credits?: number
  cost_unpriced?: boolean
}

// GET /api/overview
export interface Overview {
  active: ActiveSession[]
  today: TodayTotals
  yesterday?: YesterdaySummary
  alerts: Alert[]
  no_card: SessionWithUsage[]
  events: DomainEvent[]
}

// Evento SSE `changed`: data = {"kind": "..."}
export type StreamKind = 'cards' | 'sessions' | 'config' | 'usage' | 'prompts' | string

export interface AgentCheck { key: string; label: string; detail: string; ok: boolean }
export interface AgentDetection { agent: string; installable: boolean; status_line: boolean; spends_credits: boolean; detection: { found: boolean; path: string; version: string; checks: AgentCheck[] } }
export interface InstallReport { changed: string[]; backup: string; messages: string[] }

// GET /api/worktrees
export interface CardRef { key: string; title: string; column: Column }

// Sessão no seu worktree: vivas e encerradas nas últimas 24 h. last_activity só nas vivas.
export interface WorktreeSession extends Session { live: boolean; last_activity: string; card: CardRef | null }

export interface WorktreeGitSummary {
  dirty: boolean
  changes: number
  base?: string
  ahead: number
  behind: number
  merged_in_base: boolean
  cleanup_reason?: 'duplicate' | 'merged' | 'prunable' | 'idle' | ''
  duplicate_of?: string
}

export interface Worktree {
  path: string
  head: string
  branch: string
  main: boolean
  bare: boolean
  detached: boolean
  locked: boolean
  prunable: boolean
  lock_reason: string
  prune_reason: string
  sessions: WorktreeSession[]
  // cards: cards não concluídos cujo branch é o do worktree.
  cards: CardRef[]
  // resources: null quando o daemon não mede recursos.
  resources: WorktreeResources | null
  git_summary?: WorktreeGitSummary | null
}

// Processo que mais consome; cpu_pct em % de um núcleo (200 = dois núcleos).
export interface ProcUsage { pid: number; comm: string; cpu_pct: number; rss_bytes: number }

// measured_at null = nunca medido; pending = medição na fila (bytes é a anterior).
export interface DiskInfo { bytes: number; measured_at: string | null; pending: boolean }

// Consumo dos processos cujo cwd está no worktree (ou descendentes deles).
// ready falso = a CPU ainda não pôde ser medida (uma amostra só).
export interface WorktreeResources {
  ready: boolean
  cpu_pct: number
  rss_bytes: number
  procs: number
  top: ProcUsage[]
  cpu_cores: number
  disk: DiskInfo | null
}

export interface ProjectWorktrees {
  project: Project
  error: string
  worktrees: Worktree[]
  // orphans: sessões não encerradas cujo worktree não existe mais.
  orphans: WorktreeSession[]
}

// GET /api/worktrees/detail?project=&path=
export interface ProcDetail extends ProcUsage { cwd: string }
export interface FileChange { path: string; code: string }
export interface GitCommit { hash: string; subject: string; author: string; at: string }
export interface BranchFileStat { path: string; added: number; removed: number; binary?: boolean }
export interface GitDetail {
  staged: number
  modified: number
  untracked: number
  conflicts: number
  total_files: number
  files: FileChange[]
  commits: GitCommit[]
  // base: branch do worktree principal; compared falso = sem comparação (principal ou HEAD destacado).
  base: string
  compared: boolean
  ahead: number
  behind: number
  merged_in_base?: boolean
  merge_conflict?: boolean
  branch_files?: BranchFileStat[]
  branch_commits?: GitCommit[]
  added_total?: number
  removed_total?: number
  error: string
}
export interface WorktreeSessionDetail extends WorktreeSession { usage: Total; unpriced: boolean }
export interface WorktreeEvent { id: number; session_id: string; agent: string; kind: string; text: string; at: string }
export interface WorktreeDetail {
  project: Project
  worktree: Worktree
  processes: ProcDetail[]
  git: GitDetail | null
  sessions: WorktreeSessionDetail[]
  cards: CardRef[]
  events: WorktreeEvent[]
}

// GET /api/plan-limits?hours=24 (janelas do plano: Claude Code via status line e Antigravity via `agy usage`)
export interface PlanWindowState {
  used_pct: number
  resets_at: string | null
  received_at: string
  expired: boolean
}
export interface PlanPoint { at: string; used_pct: number }
export interface AccountPlanLimits {
  name: string
  default: boolean
  five_hour: PlanWindowState | null
  seven_day: PlanWindowState | null
  history: { five_hour: PlanPoint[] | null; seven_day: PlanPoint[] | null }
  // active_for: empresas (nomes) para as quais esta conta é a ativa agora.
  active_for?: string[]
}
export interface ProviderPlanLimits {
  agent: string
  group: string
  five_hour: PlanWindowState | null
  seven_day: PlanWindowState | null
  history: { five_hour: PlanPoint[] | null; seven_day: PlanPoint[] | null }
}
export interface PlanLimits {
  five_hour: PlanWindowState | null
  seven_day: PlanWindowState | null
  history: { five_hour: PlanPoint[] | null; seven_day: PlanPoint[] | null }
  warn_pct: number
  account?: string
  accounts?: AccountPlanLimits[]
  providers?: ProviderPlanLimits[]
  refreshable?: boolean
}

// DELETE /api/worktrees: 200 em sucesso; 409 com needs_confirm pede confirmação.
export interface RemoveWorktreeResult { removed: boolean; branch_deleted: boolean; branch_kept_reason: string }
export interface RemoveNeedsConfirm {
  error: string
  needs_confirm: true
  files: { path: string; code: string }[]
  total_files: number
  processes: { pid: number; name: string }[]
  processes_unknown?: boolean
  git_unknown?: boolean
  // Commits que só o HEAD do worktree alcança (até 20) e o total.
  commits?: { hash: string; subject: string }[]
  total_commits?: number
  rebase_in_progress?: boolean
  // Sessões vivas em outro worktree do mesmo repositório.
  repo_sessions?: number
}

// GET /api/fs/dirs?path=
export interface FsDir { name: string; path: string; git: boolean; registered: boolean }
export interface FsDirs { path: string; parent: string; dirs: FsDir[] }

// GET /api/fs/scan?path=
export interface ScanSuggestion { path: string; rel: string; name: string; source: string; registered: Project | null; blocked: string }
export interface FsScan {
  path: string
  git: boolean
  kind: 'repo' | 'monorepo' | 'group'
  name: string
  registered: Project | null
  suggestions: ScanSuggestion[]
}

// POST /api/projects/batch
export interface BatchResult { project: Project; children: Project[]; moved: { sessions: number; cards: number } }

export interface ContextKey { tool: string; key: string; count: number; tokens: number; in_tokens: number; avg_tokens: number; weight: number }
export interface ContextSession { session_id: string; card_key: string; card_title: string; started_at: string; peak_context: number; peak_pct: number; compactions: number; weight: number }
export interface ContextProject { project_id: number; weight: number; top_tool: string; top_key: string }
export interface ContextTop { keys: ContextKey[] | null; sessions: ContextSession[] | null; projects: ContextProject[] | null; context_total: number; weight_total: number }
export interface ContextTurnPoint { turn: number; at: string; tokens: number; after_compact: boolean; pct?: number; pct_only?: boolean }
export interface ContextOutput { tool: string; key: string; tokens: number; in_tokens: number; rereads: number; weight: number; at: string; subagent: boolean }
export interface ContextDetail { turns: ContextTurnPoint[] | null; top: ContextOutput[] | null }

// GET /api/rtk
export interface RtkActivation { on: string; off?: string }
export interface RtkStatus { installed: boolean; path: string; version: string; active: boolean; detail: string; activations: RtkActivation[] }
export interface RtkApplied { output: string; backup: string; status: RtkStatus }

// GET /api/rtk/savings
export interface RtkGain { available: boolean; commands: number; input_tokens: number; saved_tokens: number; savings_pct: number; oldest_day: string }
export interface RtkCompare { key: string; before_count: number; before_avg: number; after_count: number; after_avg: number; change_pct: number }
export interface RtkSavings { installed: boolean; gain: RtkGain; compare: RtkCompare[]; activations: RtkActivation[] }

export interface Memory {
  id: number
  project_id: number | null
  category: string
  rule: string
  do: string
  status: 'ativa' | 'candidata' | 'arquivada' | 'descartada'
  source: 'agente' | 'usuario' | 'napkin' | 'card'
  source_ref: string
  position: number
  needs_review: boolean
  created_at: string
  updated_at: string
  inherited: boolean
}

export interface MemoryPreview { block: string; tokens: number; chosen: number; left: number }
// merged: itens dos napkin.md unidos numa candidata global.
export interface MemoryImport { created: number; skipped: number; merged: number; files: { project_id: number; path: string; items: number; error?: string }[] }
export interface MemoryBatch { done: number[]; refused: { id: number; error: string }[] }

// Troca de conta do Claude ao fim do turno, por limite da janela (NAC-162).
export interface AccountSwitch {
  session_id: string
  card_key: string
  from: string
  to: string
  from_agent?: string
  to_agent?: string
  window: 'five_hour' | 'seven_day'
  // window_resets_at: resets_at da janela que disparou a oferta (ausente se a leitura não trazia).
  window_resets_at?: string
  pct: number
  // platform: a sessão roda num terminal da plataforma (o Cockpit reabre sozinho).
  platform: boolean
  manual?: boolean
  terminal_id?: string
  pinned?: boolean
  notice?: string
  // refused: falhou antes de qualquer efeito; o motivo vem em error.
  state: 'pending' | 'held' | 'cancelled' | 'running' | 'done' | 'failed' | 'refused'
  forced: boolean
  old_terminal_id: string
  new_terminal_id: string
  error: string
  created_at: string
}

export interface AccountOption {
  name: string
  agent?: string
  account?: string
  label?: string
  pct: number
  has_pct?: boolean
  logged_in: boolean
  over_limit: boolean
  same_conversation?: boolean
}

export interface TerminalAccounts {
  session_id: string
  agent?: string
  current: string
  turn_open: boolean
  options: AccountOption[]
}

// GET /api/accounts (contas do Claude). active_by_company: id da empresa
// (string) -> conta do Claude ativa nela agora.
export interface AccountStatus { logged_in: boolean; email: string; org_name: string; subscription_type: string }
export interface AccountView { name: string; config_dir: string; default: boolean; projects: number; status: AccountStatus | null }
export interface AccountsResp { accounts: AccountView[]; projects: Record<string, string> | null; managed: boolean; active_by_company?: Record<string, string> }

// PUT /api/accounts/{name}/assignments: substitui tudo. position é o índice
// entre as outras contas da empresa (0 = principal); empresa omitida perde a
// conta; projeto desta conta omitido fica sem ligação própria.
export interface ClaudeAssignments { companies: { id: number; position: number }[]; projects: number[] }

// GET /api/platform-accounts: contas do GitHub e do Trello. O token nunca vem
// na resposta; hint é o fim dele ("••••abcd"). storage diz onde o segredo
// está: chaveiro do sistema ou arquivo protegido (chaveiro indisponível).
export type PlatformProvider = 'github' | 'trello'
export interface PlatformAccount {
  id: number
  provider: PlatformProvider
  name: string
  login: string
  hint: string
  storage: 'keychain' | 'file'
  checked_at: string | null
  check_error: string
  created_at: string
  companies: number[]
  projects: number[]
}
// key: só a chave da API do Trello.
export interface PlatformSecret { token: string; key?: string }
export interface NewPlatformAccount extends PlatformSecret { provider: PlatformProvider; name: string }
export interface PlatformLinks { companies: number[]; projects: number[] }

// Integração com o Trello (fatia 1): JSON das rotas /api/projects/{id}/trello.
// O token e a chave nunca vêm aqui; só ids e nomes.
export type TrelloConflictRule = 'cockpit' | 'trello' | 'recent'
export interface TrelloBoard {
  project_id: number
  account_id: number
  board_id: string
  board_name: string
  send_enabled: boolean
  dry_run: boolean
  conflict: TrelloConflictRule
  // Vazio nos três grupos = usar o padrão do projeto (conflict).
  conflict_column: TrelloConflictRule | ''
  conflict_text: TrelloConflictRule | ''
  conflict_people: TrelloConflictRule | ''
  imported_at: string | null
}
export interface TrelloList { project_id: number; list_id: string; name: string; column: Column | null; primary: boolean; closed: boolean }
export interface TrelloMember { project_id: number; member_id: string; username: string; full_name: string; assignee: string }
export interface TrelloState {
  connected: boolean
  board: TrelloBoard | null
  lists: TrelloList[]
  members: TrelloMember[]
  linked: number
}
export interface TrelloBoardChoice { id: string; name: string }
export interface TrelloConnect { account_id: number; board_id: string }
export interface TrelloMapBody {
  lists: { list_id: string; column: Column | null; primary: boolean }[]
  members: { member_id: string; assignee: string }[]
  conflict: { default: TrelloConflictRule; column: TrelloConflictRule | ''; text: TrelloConflictRule | ''; people: TrelloConflictRule | '' }
}
export interface TrelloPlannedCard {
  trello_card_id: string; list_id: string; short_link: string; title: string; goal: string; done_when: string
  due_at: string | null; assignee: string; column: Column; type: string; priority: string; labels: string[]; warnings: string[]
}
export interface TrelloSkip { trello_card_id: string; title: string; reason: string }
export interface TrelloPlan { cards: TrelloPlannedCard[]; skipped: TrelloSkip[]; by_column: Record<string, number> }
export interface TrelloImportResult { created: number; skipped: number }
