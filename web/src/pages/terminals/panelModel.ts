import { customTitle, type TerminalInfo } from '../../api/terminals'
import { agentInfo } from '../../ui/agents'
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

// Rótulo da aba: o título do usuário, ou "Agente · card/projeto/pasta".
export function tabLabel(t: TerminalInfo, cardKey: string, projectName: string): string {
  const custom = customTitle(t)
  if (custom) return custom
  const folder = (t.dir ?? '').split('/').filter(Boolean).pop() ?? ''
  const x = cardKey || projectName || folder
  const name = agentInfo(t.agent).name
  return x ? `${name} · ${x}` : name
}

// Abas: as da lista filtrada; o ativo que o filtro tirou volta na posição que
// ocupa em `all`. Na dúvida, no fim.
export function tabStrip(shown: TerminalInfo[], all: TerminalInfo[], active: string): TerminalInfo[] {
  if (shown.some((t) => t.id === active)) return shown
  const at = all.findIndex((t) => t.id === active)
  if (at < 0) return shown
  const pos = new Map(all.map((t, i) => [t.id, i]))
  let i = shown.findIndex((t) => (pos.get(t.id) ?? -1) > at)
  if (i < 0) i = shown.length
  return [...shown.slice(0, i), all[at], ...shown.slice(i)]
}

// Faixa do painel: o ativo entra sempre, mesmo que a sessão casada o tenha
// levado para outro projeto (fora da grade da aba atual): aí vai para o fim.
export function panelStrip(shown: TerminalInfo[], grid: TerminalInfo[], active: TerminalInfo): TerminalInfo[] {
  const ref = grid.some((t) => t.id === active.id) ? grid : [...grid, active]
  return tabStrip(shown, ref, active.id)
}

// Aba que assume quando `gone` sai: a vizinha à direita, senão à esquerda.
export function nextActive(prevIds: string[], gone: string, nowIds: Set<string>): string | null {
  const at = prevIds.indexOf(gone)
  if (at < 0) return null
  return prevIds.slice(at + 1).find((id) => nowIds.has(id)) ?? prevIds.slice(0, at).reverse().find((id) => nowIds.has(id)) ?? null
}
