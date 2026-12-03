import type { BacklogRow, Member } from './types'

// O que origemTexto lê: a linha do backlog ou o card do item (sem owner_name, vale "um dev").
export type Origem = Pick<BacklogRow, 'created_by'> & {
  created_origin?: string; created_via?: string; backlog_by?: number | null; owner_name?: string
}

// Texto de origem de uma linha do backlog ou de um item (D16): quem trouxe a história e por onde.
export function origemTexto(row: Origem, membros: Map<number, Member>): string {
  const nome = (id: number | null | undefined) => (id == null ? '' : membros.get(id)?.name ?? '')
  const autor = nome(row.created_by) || 'alguém'
  const via = row.created_via
  switch (row.created_origin) {
    case 'web': return `criada por ${autor} pela web`
    case 'mcp': return `criada por ${autor}${via ? ` no ${via}` : ''}, via MCP`
    case 'markdown': return `colada de um markdown${via ? ` do ${via}` : ''}`
    case 'terminal': return `criada por ${autor} pelo terminal (nobre team)`
    case 'sync': {
      const quem = row.owner_name ? `aberto pelo agente de ${row.owner_name}` : 'aberto pelo agente de um dev'
      const por = nome(row.backlog_by)
      return por ? `${quem}, aprovado por ${por}` : quem
    }
    default: return `criada por ${autor}`
  }
}

// Por onde veio uma pergunta ou mudança, curto, para a linha de cabeçalho.
const ORIGEM_CURTA: Record<string, string> = { web: 'web', mcp: 'MCP', terminal: 'terminal', markdown: 'markdown', agent: 'agente', sync: 'agente' }
export const origemCurta = (o: string) => ORIGEM_CURTA[o] ?? (o || 'web')
