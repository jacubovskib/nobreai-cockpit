import type { TerminalInfo } from '../../api/terminals'
import type { Card, Memory, Project } from '../../api/types'
import { matches } from './inputModel'

// Itens por aba da coluna de peças; o resto some atrás de "Refine a busca".
export const MAX_COLUMN = 50
// Teto da fonte do terminal que o painel só assiste (`nobre run` ou já
// encerrado ao abrir); na grade é 13.
export const RUN_MAX_FONT = 22

// Não concluídos: o card do terminal primeiro, depois o mais recente. Sem corte.
export function columnCards(cards: Card[], cardKey: string, query: string): Card[] {
  return cards
    .filter((c) => c.column !== 'concluido')
    .filter((c) => matches(query, c.key, c.title))
    .sort((a, b) => {
      if (cardKey !== '' && (a.key === cardKey) !== (b.key === cardKey)) return a.key === cardKey ? -1 : 1
      return a.updated_at < b.updated_at ? 1 : a.updated_at > b.updated_at ? -1 : 0
    })
}

// A lista por projeto já vem do servidor com as herdadas. Sem corte.
export function columnMemories(mems: Memory[], project: Project | null, query: string): Memory[] {
  return mems
    .filter((m) => m.status === 'ativa')
    .filter((m) => project !== null || m.project_id === null)
    .filter((m) => matches(query, m.rule, m.do))
}

export const isRun = (t: TerminalInfo): boolean => t.origin === 'nobre run'
