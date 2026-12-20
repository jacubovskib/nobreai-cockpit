import { useQueries, useQuery } from '@tanstack/react-query'
import { teamApi } from '../../api'
import { storyKey } from '../../queries'
import type { Card, StoryView } from '../../types'

// Cards do time sem filtro: a mesma chave do Board dos agentes e da paleta, para dividir o cache.
export const useTeamCards = () =>
  useQuery({ queryKey: ['cards', ''], queryFn: () => teamApi<Card[]>('/api/cards') })

// Histórias de várias chaves de uma vez, na mesma chave de cache de useStory.
export const useStories = (keys: string[]) =>
  useQueries({
    queries: keys.map((key) => ({
      queryKey: storyKey(key),
      queryFn: () => teamApi<StoryView>(`/api/cards/${encodeURIComponent(key)}/story`),
      retry: false,
    })),
  })
