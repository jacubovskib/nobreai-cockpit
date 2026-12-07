import { post } from '../../api/client'
import type { Card, Project } from '../../api/types'

// Valor do seletor de projeto para "Outra pasta…".
export const OTHER = 'outra'

// Cards não concluídos do projeto e dos filhos dele, o mais recente primeiro.
export function cardsForProject(cards: Card[], projects: Project[], projectId: number): Card[] {
  const ids = new Set([projectId, ...projects.filter((p) => p.parent_id === projectId).map((p) => p.id)])
  return cards
    .filter((c) => ids.has(c.project_id) && c.column !== 'concluido')
    .sort((a, b) => (a.updated_at < b.updated_at ? 1 : a.updated_at > b.updated_at ? -1 : 0))
}

// Sem card, o daemon abre o agente na pasta; com card, a rota Continuar decide
// pasta, branch e pacote de retomada. Devolve o id do terminal.
export async function createTerminal(a: {
  agent: string
  dir: string
  cardKey: string
  title?: string
  force?: boolean
  model?: string
  effort?: string
}): Promise<string> {
  const title = a.title?.trim() ? { title: a.title.trim() } : {}
  const model = a.model?.trim() ? { model: a.model.trim() } : {}
  const effort = a.effort?.trim() ? { effort: a.effort.trim() } : {}
  if (a.cardKey === '') {
    const t = await post<{ id: string }>('/api/terminals', { agent: a.agent, dir: a.dir, ...title, ...model, ...effort })
    return t.id
  }
  const r = await post<{ terminal_id?: string }>(`/api/cards/${encodeURIComponent(a.cardKey)}/continue`, {
    agent: a.agent, mode: 'background', ...title, ...model, ...effort, ...(a.force ? { force: true } : {}),
  })
  // Sem terminal_id o agente abriu em janela do sistema: não há o que mostrar aqui.
  if (!r?.terminal_id) throw new Error('O agente abriu fora do Cockpit.')
  return r.terminal_id
}
