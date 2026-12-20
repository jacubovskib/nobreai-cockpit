import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { del, get, post, put } from './client'
import type { AgentDetection, CardDetail, CardSummary, Company, Limit, Price, Project, Prompt, PromptHistoryPage, Health, Overview, ProjectWorktrees, PromptEvent, WorktreeDetail, Settings, SessionWithUsage, Total, PlanLimits, ContextTop, ContextDetail, ContextLive, LiveContextSummary, RtkStatus, RtkApplied, RtkSavings, Memory, MemoryPreview, TeamInfo, AccountSwitch, TerminalAccounts, AccountsResp, ClaudeAssignments, NewPlatformAccount, PlatformAccount, PlatformLinks, PlatformSecret, TrelloState, TrelloBoardChoice, TrelloConnect, TrelloMapBody, TrelloPlan, TrelloImportResult } from './types'

export const useHealth = () =>
  useQuery({ queryKey: ['health'], queryFn: () => get<Health>('/api/health'), refetchInterval: 15000, retry: false })

export const useTeam = () =>
  useQuery({
    queryKey: ['team'],
    queryFn: () => get<TeamInfo>('/api/team'),
    retry: false,
    refetchInterval: (q) => (q.state.data?.status?.login?.state === 'pendente' ? 2000 : false),
  })

export const useSettings = () =>
  useQuery({ queryKey: ['settings'], queryFn: () => get<Settings>('/api/settings') })

// Os alertas do plano dependem do relógio (reinício da janela): relê a cada minuto.
export const useOverview = (project?: number | null, exact = false, company?: number | 'none' | null) =>
  useQuery({
    queryKey: ['overview', project ?? null, exact, company ?? null],
    queryFn: () => {
      const q = new URLSearchParams()
      if (project != null) {
        q.set('project', String(project))
        if (exact) q.set('exact', '1')
      } else if (company != null) {
        q.set('company', String(company))
      }
      const qs = q.toString()
      return get<Overview>(qs ? `/api/overview?${qs}` : '/api/overview')
    },
    refetchInterval: 60000,
  })

export const useCards = () =>
  useQuery({ queryKey: ['cards'], queryFn: () => get<CardSummary[]>('/api/cards') })

// Os arquivados ficam fora de useCards; a chave começa por 'cards' para ser
// invalidada junto.
export const useArchivedCards = (enabled: boolean) =>
  useQuery({ queryKey: ['cards', 'archived'], queryFn: () => get<CardSummary[]>('/api/cards?archived=1'), enabled })

// Depois de arquivar, restaurar ou excluir: o card (e as filhas) muda de lugar.
export function useRefreshCards() {
  const qc = useQueryClient()
  return () => Promise.all(['cards', 'card', 'overview'].map((k) => qc.invalidateQueries({ queryKey: [k] })))
}

export const useProjects = () =>
  useQuery({ queryKey: ['projects'], queryFn: () => get<Project[]>('/api/projects') })

export const useCompanies = (enabled = true) =>
  useQuery({ queryKey: ['companies'], queryFn: () => get<Company[]>('/api/companies'), enabled })

export const useCard = (key: string) =>
  useQuery({ queryKey: ['card', key], queryFn: () => get<CardDetail>(`/api/cards/${encodeURIComponent(key)}`), retry: false })

export const usePrompts = () =>
  useQuery({ queryKey: ['prompts'], queryFn: () => get<Prompt[]>('/api/prompts') })

export const useLimits = () =>
  useQuery({ queryKey: ['limits'], queryFn: () => get<Limit[]>('/api/limits') })

export const usePrices = () =>
  useQuery({ queryKey: ['prices'], queryFn: () => get<Price[]>('/api/prices') })

// group: agent | card | session | day_agent | model | project. from/to: AAAA-MM-DD locais, [from, to).
export const useTotals = (group: string, from?: string, to?: string, project?: number | null, exact = false, company?: number | 'none' | null) =>
  useQuery({
    queryKey: ['usage', 'totals', group, from ?? '', to ?? '', project ?? null, exact, project == null ? (company ?? null) : null],
    queryFn: () => {
      const q = new URLSearchParams({ group })
      if (from) q.set('from', from)
      if (to) q.set('to', to)
      if (project != null) {
        q.set('project', String(project))
        if (exact) q.set('exact', '1')
      } else if (company != null) {
        q.set('company', String(company))
      }
      return get<Total[]>(`/api/usage/totals?${q}`)
    },
  })

export const useSessions = (limit = 50) =>
  useQuery({ queryKey: ['sessions', limit], queryFn: () => get<SessionWithUsage[]>(`/api/sessions?limit=${limit}`) })

export const usePromptEvents = (limit = 50) =>
  useQuery({ queryKey: ['events', 'prompt', limit], queryFn: () => get<PromptEvent[]>(`/api/events?kind=prompt&limit=${limit}`) })

export const usePromptHistory = (params: { limit?: number; offset?: number; q?: string; agent?: string } = {}) => {
  const limit = params.limit ?? 20
  const offset = params.offset ?? 0
  const q = params.q?.trim() ?? ''
  const agent = params.agent?.trim() ?? ''
  return useQuery({
    queryKey: ['events', 'prompt', 'history', limit, offset, q, agent],
    queryFn: () => {
      const sp = new URLSearchParams({ limit: String(limit), offset: String(offset) })
      if (q) sp.set('q', q)
      if (agent) sp.set('agent', agent)
      return get<PromptHistoryPage>(`/api/prompts/history?${sp}`)
    },
    placeholderData: keepPreviousData,
  })
}

export const useAgents = () =>
  useQuery({ queryKey: ['agents'], queryFn: () => get<AgentDetection[]>('/api/agents') })

export const useWorktrees = () =>
  // CPU e memória mudam sem evento no stream: a página atualiza a cada 5 s
  // (o react-query só repete enquanto alguém observa a consulta).
  useQuery({ queryKey: ['worktrees'], queryFn: () => get<ProjectWorktrees[]>('/api/worktrees'), refetchInterval: 5000 })

export const useWorktreeDetail = (project: string, path: string) =>
  useQuery({
    queryKey: ['worktrees', 'detail', project, path],
    queryFn: () => get<WorktreeDetail>(`/api/worktrees/detail?${new URLSearchParams({ project, path })}`),
    refetchInterval: 5000,
    retry: false,
    enabled: !!project && !!path,
  })

// A hora relativa ("reinicia em…") muda sem evento: relê a cada minuto.
export const usePlanLimits = (hours = 24, project?: number | null, exact = false, company?: number | 'none' | null) =>
  useQuery({
    queryKey: ['plan', hours, project ?? null, exact, project == null ? (company ?? null) : null],
    queryFn: () => {
      const q = new URLSearchParams({ hours: String(hours) })
      if (project != null) {
        q.set('project', String(project))
        if (exact) q.set('exact', '1')
      } else if (company != null) {
        q.set('company', String(company))
      }
      return get<PlanLimits>(`/api/plan-limits?${q}`)
    },
    refetchInterval: 60000,
  })

export const useContextTop = (from?: string, to?: string, project?: number | null, exact = false, company?: number | 'none' | null) =>
  useQuery({
    queryKey: ['context', 'top', from ?? '', to ?? '', project ?? null, exact, project == null ? (company ?? null) : null],
    queryFn: () => {
      const q = new URLSearchParams()
      if (from) q.set('from', from)
      if (to) q.set('to', to)
      if (project != null) {
        q.set('project', String(project))
        if (exact) q.set('exact', '1')
      } else if (company != null) {
        q.set('company', String(company))
      }
      return get<ContextTop>(`/api/context/top?${q}`)
    },
  })

export const useContextSession = (id: string | null) =>
  useQuery({
    queryKey: ['context', 'session', id],
    queryFn: () => get<ContextDetail>(`/api/context/sessions/${encodeURIComponent(id!)}`),
    enabled: id !== null,
  })

export const useRtk = () =>
  useQuery({ queryKey: ['rtk'], queryFn: () => get<RtkStatus>('/api/rtk') })

export const useRtkPreview = (action: 'activate' | 'deactivate' | null) =>
  useQuery({
    queryKey: ['rtk', 'preview', action],
    queryFn: () => get<{ output: string }>(`/api/rtk/preview?action=${action}`),
    enabled: action !== null,
    gcTime: 0,
    retry: false,
  })

export function useRtkApply() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (action: 'activate' | 'deactivate') => post<RtkApplied>('/api/rtk', { action }),
    onSuccess: () => Promise.all([qc.invalidateQueries({ queryKey: ['rtk'] }), qc.invalidateQueries({ queryKey: ['rtk-savings'] }), qc.invalidateQueries({ queryKey: ['overview'] }), qc.invalidateQueries({ queryKey: ['config-log'] })]),
  })
}

// Chave própria: o kind usage atualiza a economia sem refazer o estado do RTK
// (rtk --version) nem a prévia.
export const useRtkSavings = (from?: string, to?: string, project?: number | null, exact = false, company?: number | 'none' | null) =>
  useQuery({
    queryKey: ['rtk-savings', from ?? '', to ?? '', project ?? null, exact, project == null ? (company ?? null) : null],
    queryFn: () => {
      const q = new URLSearchParams()
      if (from) q.set('from', from)
      if (to) q.set('to', to)
      if (project != null) {
        q.set('project', String(project))
        if (exact) q.set('exact', '1')
      } else if (company != null) {
        q.set('company', String(company))
      }
      return get<RtkSavings>(`/api/rtk/savings?${q}`)
    },
  })

// family: numa raiz sem app escolhido, inclui as memórias dos apps (filhos).
export const useMemories = (projectId: number | null, family = false) =>
  useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['memories', 'list', projectId, family],
    queryFn: () => get<Memory[]>(projectId === null ? '/api/memories' : `/api/memories?project=${projectId}${family ? '&family=1' : ''}`),
  })

export const useMemoryPreview = (projectId: number | null) =>
  useQuery({
    queryKey: ['memories', 'preview', projectId],
    enabled: projectId !== null,
    queryFn: () => get<MemoryPreview>(`/api/memories/preview?project=${projectId}`),
  })

// Sessão parada não manda evento: a cada 30 s o medidor refaz a consulta
// para o tempo parado e o "parada além do cache" andarem.
export const useContextLive = () =>
  useQuery({ queryKey: ['context-live'], queryFn: () => get<LiveContextSummary[]>('/api/context/live'), refetchInterval: 30_000 })

export const useSessionContext = (id: string) =>
  useQuery({
    queryKey: ['session-context', id],
    queryFn: () => get<ContextLive>(`/api/sessions/${encodeURIComponent(id)}/context`),
    refetchInterval: 30_000,
  })

export interface TeamNotification {
  id: number
  triage_id: number
  // 'triage' (resumo do agente) ou um aviso da caixa de entrada do time:
  // card_assigned, question_answered, blocked, scope_changed...
  kind: string
  card_key: string
  project_path: string
  project_name: string
  title: string
  goal: string
  done_when: string
  requested_by: string
  status: 'pending' | 'summarizing' | 'done' | 'error'
  summary: string
  error: string
  received_at: string
  completed_at: string | null
  read_at: string | null
}

export const useTeamNotifications = () =>
  useQuery({
    queryKey: ['team-notifications'],
    queryFn: () => get<TeamNotification[]>('/api/team/notifications'),
    refetchInterval: 10_000,
    retry: false,
  })

export function useMarkTeamNotificationRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => post<void>(`/api/team/notifications/${id}/read`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['team-notifications'] }),
  })
}

// useSetClaudeAssignments grava numa chamada só as empresas (com a posição) e
// os projetos da conta do Claude. Os cartões leem as listas das empresas, por
// isso companies entra no que se relê.
export function useSetClaudeAssignments() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ name, body }: { name: string; body: ClaudeAssignments }) =>
      put<AccountsResp>(`/api/accounts/${encodeURIComponent(name)}/assignments`, body),
    onSuccess: () => Promise.all(['accounts', 'companies', 'plan', 'overview', 'config-log'].map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  })
}

// Contas do GitHub e do Trello. Sem área segura (modo demo) a lista responde
// 503, e a tela mostra um aviso: retry desligado para não esperar o recuo.
export const usePlatformAccounts = () =>
  useQuery({ queryKey: ['platform-accounts'], queryFn: () => get<PlatformAccount[]>('/api/platform-accounts'), retry: false })

// As mutações das plataformas levam o token nas variáveis: gcTime 0 tira a
// mutação do cache assim que o formulário sai da tela. O token nunca vai na
// URL nem em chave de cache.
function usePlatformMutation<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    gcTime: 0,
    onSuccess: () => Promise.all(['platform-accounts', 'config-log'].map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  })
}

export const useCreatePlatformAccount = () =>
  usePlatformMutation((body: NewPlatformAccount) => post<PlatformAccount>('/api/platform-accounts', body))

export const useReplacePlatformSecret = () =>
  usePlatformMutation(({ id, body }: { id: number; body: PlatformSecret }) => put<PlatformAccount>(`/api/platform-accounts/${id}/secret`, body))

export const useCheckPlatformAccount = () =>
  usePlatformMutation((id: number) => post<PlatformAccount>(`/api/platform-accounts/${id}/check`))

export const useSetPlatformLinks = () =>
  usePlatformMutation(({ id, body }: { id: number; body: PlatformLinks }) => put<PlatformAccount>(`/api/platform-accounts/${id}/links`, body))

export const useDeletePlatformAccount = () =>
  usePlatformMutation((id: number) => del<null>(`/api/platform-accounts/${id}`))

export const useAccountSwitches = () =>
  useQuery({
    queryKey: ['account-switches'],
    queryFn: () => get<AccountSwitch[]>('/api/account-switches'),
    retry: false,
  })

export const useAccountOptions = () =>
  useQuery({
    queryKey: ['account-options'],
    queryFn: () => get<Record<string, TerminalAccounts>>('/api/account-options'),
    retry: false,
  })

export function useRequestAccountSwitch() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { terminal_id: string; to?: string; to_agent?: string }) => post<AccountSwitch>('/api/account-switches', body),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ['account-switches'] })
      void qc.invalidateQueries({ queryKey: ['account-options'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
    },
  })
}

export function useCancelAccountSwitch() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (session: string) => post<void>(`/api/account-switches/${encodeURIComponent(session)}/cancel`),
    onSettled: () => { void qc.invalidateQueries({ queryKey: ['account-switches'] }); void qc.invalidateQueries({ queryKey: ['overview'] }) },
  })
}

// onNavigate roda junto com a navegação para o terminal novo (o alerta do topo
// fecha o popover); fica no hook pelo mesmo motivo da navegação.
export function useReopenAccountSwitch(opts: { onNavigate?: () => void } = {}) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  return useMutation({
    mutationFn: (session: string) => post<{ terminal_id: string }>(`/api/account-switches/${encodeURIComponent(session)}/reopen`),
    // A navegação fica no hook (não no callback do mutate): o banner pode
    // desmontar antes da resposta, quando a troca vira 'done' pelo stream.
    onSuccess: (r) => {
      if (!r?.terminal_id) return
      navigate(`/terminals?id=${encodeURIComponent(r.terminal_id)}`)
      opts.onNavigate?.()
    },
    onSettled: () => { void qc.invalidateQueries({ queryKey: ['account-switches'] }); void qc.invalidateQueries({ queryKey: ['overview'] }) },
  })
}

// useRetryAccountSwitch tenta de novo uma troca recusada. Da plataforma o
// servidor responde 204 (a troca volta a pendente e roda já sem turno aberto,
// ou ao fim do turno); do sistema, {terminal_id} do terminal novo, e a
// navegação (com onNavigate) fica no hook pelo mesmo motivo do reabrir.
export function useRetryAccountSwitch(opts: { onNavigate?: () => void } = {}) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  return useMutation({
    mutationFn: (session: string) => post<{ terminal_id: string } | null>(`/api/account-switches/${encodeURIComponent(session)}/retry`),
    onSuccess: (r) => {
      if (!r?.terminal_id) return
      navigate(`/terminals?id=${encodeURIComponent(r.terminal_id)}`)
      opts.onNavigate?.()
    },
    onSettled: () => { void qc.invalidateQueries({ queryKey: ['account-switches'] }); void qc.invalidateQueries({ queryKey: ['overview'] }) },
  })
}

// useDismissAccountSwitch dispensa uma troca recusada: o servidor a guarda como
// cancelada (some a faixa e o alerta, sem nova oferta abaixo de 100%).
export function useDismissAccountSwitch() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (session: string) => post<void>(`/api/account-switches/${encodeURIComponent(session)}/dismiss`),
    onSettled: () => { void qc.invalidateQueries({ queryKey: ['account-switches'] }); void qc.invalidateQueries({ queryKey: ['overview'] }) },
  })
}

// Integração com o Trello. O estado do projeto é a única chave de cache; toda
// mutação o invalida. Sem área segura (modo demo) as rotas respondem 503.
export const useTrelloState = (projectId: number | null) =>
  useQuery({
    queryKey: ['trello', projectId],
    queryFn: () => get<TrelloState>(`/api/projects/${projectId}/trello`),
    enabled: projectId != null,
    retry: false,
  })

export const useTrelloBoards = (accountId: number | null) =>
  useQuery({
    queryKey: ['trello-boards', accountId],
    queryFn: () => get<TrelloBoardChoice[]>(`/api/platform-accounts/${accountId}/trello/boards`),
    enabled: accountId != null,
    retry: false,
  })

function useTrelloMutation<V, R>(fn: (v: V) => Promise<R>, refresh = ['trello', 'cards', 'overview', 'config-log']) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: () => Promise.all(refresh.map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  })
}

export const useTrelloConnect = (projectId: number) =>
  useTrelloMutation((body: TrelloConnect) => put<TrelloState>(`/api/projects/${projectId}/trello`, body))

export const useTrelloSaveMap = (projectId: number) =>
  useTrelloMutation((body: TrelloMapBody) => put<TrelloState>(`/api/projects/${projectId}/trello/map`, body))

// A pré-visualização relê o quadro e grava listas e membros novos: invalida só o estado do Trello.
export const useTrelloPreview = (projectId: number) =>
  useTrelloMutation(() => post<TrelloPlan>(`/api/projects/${projectId}/trello/preview`), ['trello'])

export const useTrelloImport = (projectId: number) =>
  useTrelloMutation(() => post<TrelloImportResult>(`/api/projects/${projectId}/trello/import`))

export const useTrelloDisconnect = (projectId: number) =>
  useTrelloMutation(() => del<null>(`/api/projects/${projectId}/trello`))
