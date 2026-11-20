import { useQuery } from '@tanstack/react-query'
import { teamApi } from './api'
import type { CardDetail, Member, Project } from './types'

// noRedirect: na tela de login um 401 é esperado e não deve redirecionar.
export const useMe = (noRedirect = false) =>
  useQuery({ queryKey: ['me'], queryFn: () => teamApi<Member>('/api/me', { noRedirect }), retry: false })
export const useMembers = () => useQuery({ queryKey: ['members'], queryFn: () => teamApi<Member[]>('/api/members') })
export const useProjects = () => useQuery({ queryKey: ['projects'], queryFn: () => teamApi<Project[]>('/api/projects') })
export const cardDetailKey = (key: string) => ['card', key] as const
export const cardDetailQuery = (key: string) => ({
  queryKey: cardDetailKey(key),
  queryFn: () => teamApi<CardDetail>(`/api/cards/${encodeURIComponent(key)}`),
})
