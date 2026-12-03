import type { BacklogRow, Member } from './types'

// Texto de origem de uma linha do backlog (D16): quem trouxe a história e por onde.
export function origemTexto(row: BacklogRow, membros: Map<number, Member>): string {
  const nome = (id: number | null) => (id == null ? '' : membros.get(id)?.name ?? '')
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
