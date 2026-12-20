import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, teamApi, teamFetch } from './api'
import type { CardDetail, CardTriage, InboxItem, Me, Member, Project, Sprint, SprintBoard, StoryView } from './types'

// noRedirect: na tela de login um 401 é esperado e não deve redirecionar.
export const useMe = (noRedirect = false) =>
  useQuery({ queryKey: ['me'], queryFn: () => teamApi<Me>('/api/me', { noRedirect }), retry: false })
export const useMembers = () => useQuery({ queryKey: ['members'], queryFn: () => teamApi<Member[]>('/api/members') })
export const useProjects = () => useQuery({ queryKey: ['projects'], queryFn: () => teamApi<Project[]>('/api/projects') })
export const cardDetailKey = (key: string) => ['card', key] as const
export const cardDetailQuery = (key: string) => ({
  queryKey: cardDetailKey(key),
  queryFn: () => teamApi<CardDetail>(`/api/cards/${encodeURIComponent(key)}`),
})

// Configuração do time; stale_after_min vale para o aviso "sem notícia" do board.
export interface TeamSettings { name: string; key_prefix: string; stale_after_min?: number
  po_member_id?: number | null; timezone?: string; sprint_days?: number; forecast_mode?: string }
export const useSettings = () => useQuery({ queryKey: ['settings'], queryFn: () => teamApi<TeamSettings>('/api/settings'), retry: false })

export type TeamStatus = { members: number; devices_synced: number }
// Rodapé da barra lateral: recarrega a cada 30 s; falhar quer dizer "sem conexão".
export const useTeamStatus = () =>
  useQuery({ queryKey: ['team-status'], queryFn: () => teamApi<TeamStatus>('/api/team-status'), refetchInterval: 30_000, retry: false })

// Sprint ativo já calculado. 204 = sem sprint ativo; X-Sprint-Planejado traz o número do planejado, se houver.
export type SprintBoardResult = { board: SprintBoard | null; planned: number | null }
export async function fetchSprintBoard(): Promise<SprintBoardResult> {
  let res: Response
  try {
    res = await teamFetch('/api/sprint')
  } catch {
    throw new ApiError(0, 'sem conexão com o servidor')
  }
  if (res.status === 204) {
    const n = Number(res.headers.get('X-Sprint-Planejado'))
    return { board: null, planned: Number.isInteger(n) && n > 0 ? n : null }
  }
  const text = await res.text()
  let data: unknown = null
  try { data = text ? JSON.parse(text) : null } catch { data = null }
  if (!res.ok) throw new ApiError(res.status, (data as { error?: string } | null)?.error || 'erro inesperado')
  return { board: data as SprintBoard, planned: null }
}
export const sprintBoardKey = ['sprint'] as const
export const useSprintBoard = () => useQuery({ queryKey: sprintBoardKey, queryFn: fetchSprintBoard, retry: false })

// Encerrar sprint: items leva o destino de cada item não aceito. Ao terminar, recarrega sprint e backlog.
export type CloseChoice = 'next' | 'backlog'
export function useCloseSprint() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, items }: { id: number; items: Record<string, CloseChoice> }) =>
      teamApi<{ closed: Sprint; next: Sprint }>(`/api/sprints/${id}/close`, { method: 'POST', body: { items } }),
    onSuccess: () => Promise.all([
      qc.invalidateQueries({ queryKey: sprintBoardKey }),
      qc.invalidateQueries({ queryKey: ['backlog'] }),
    ]),
  })
}

export const storyKey = (key: string) => ['story', key] as const
export const useStory = (key: string) =>
  useQuery({ queryKey: storyKey(key), queryFn: () => teamApi<StoryView>(`/api/cards/${encodeURIComponent(key)}/story`), enabled: !!key, retry: false })

// Sprints do time; a história usa o ativo e o planejado no seletor de sprint.
export const useSprints = (enabled = true) =>
  useQuery({ queryKey: ['sprints'], queryFn: () => teamApi<Sprint[]>('/api/sprints'), enabled })

// Mutação da página da história: ao terminar, com sucesso ou não (um PUT que
// falha depois do DELETE já mudou o item), recarrega a história, o card, o
// sprint, o backlog e a lista de cards.
export function useStoryMutation<V = void>(key: string, fn: (v: V) => Promise<unknown>) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSettled: () => Promise.all([
      qc.invalidateQueries({ queryKey: storyKey(key) }),
      qc.invalidateQueries({ queryKey: cardDetailKey(key) }),
      qc.invalidateQueries({ queryKey: sprintBoardKey }),
      qc.invalidateQueries({ queryKey: ['backlog'] }),
      qc.invalidateQueries({ queryKey: ['cards'] }),
    ]),
  })
}

export const triagesKey = ['triages'] as const
export const useTriages = () =>
  useQuery({
    queryKey: triagesKey,
    queryFn: () => teamApi<CardTriage[]>('/api/triages'),
    refetchInterval: 4_000,
    retry: false,
  })

export function useMarkTriageSeen() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => teamApi<void>(`/api/triages/${id}/seen`, { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: triagesKey }),
  })
}

// Caixa de entrada: a contagem recarrega a cada 15 s; falhar não derruba a tela.
export const inboxKey = ['inbox'] as const
export type InboxData = { items: InboxItem[]; unread: number }
export const useInbox = () =>
  useQuery({ queryKey: inboxKey, queryFn: () => teamApi<InboxData>('/api/inbox'), refetchInterval: 15_000, retry: false })

export function useMarkInboxRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => teamApi<void>(`/api/inbox/${id}/read`, { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: inboxKey }),
  })
}

export function useMarkAllInboxRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => teamApi<void>('/api/inbox/read-all', { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: inboxKey }),
  })
}
