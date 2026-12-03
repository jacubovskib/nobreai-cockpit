import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, teamApi, teamFetch } from './api'
import type { CardDetail, Me, Member, Project, Sprint, SprintBoard, StoryView } from './types'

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
