import { useQuery } from '@tanstack/react-query'
import { teamApi } from './api'
import type { CardDetail, Me, Member, Project } from './types'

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
