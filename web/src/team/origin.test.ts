import { origemTexto } from './origin'
import type { BacklogRow, Member } from './types'

const m = (id: number, name: string) => [id, { id, name } as Member] as const
const membros = new Map([m(1, 'Ana'), m(2, 'Bruno'), m(3, 'Carla')])
const row = (o: Partial<BacklogRow>) => ({ created_by: 1, created_origin: 'web', created_via: '', backlog_by: null, owner_name: '', ...o }) as BacklogRow

describe('origemTexto', () => {
  it('MCP com agente', () => expect(origemTexto(row({ created_origin: 'mcp', created_via: 'Claude' }), membros)).toBe('criada por Ana no Claude, via MCP'))
  it('web', () => expect(origemTexto(row({}), membros)).toBe('criada por Ana pela web'))
  it('markdown colado', () => expect(origemTexto(row({ created_origin: 'markdown', created_via: 'Gemini' }), membros)).toBe('colada de um markdown do Gemini'))
  it('agente do dev aprovado', () => expect(origemTexto(row({ created_origin: 'sync', owner_name: 'Carla', backlog_by: 1 }), membros)).toBe('aberto pelo agente da Carla, aprovado por Ana'))
  it('terminal', () => expect(origemTexto(row({ created_by: 2, created_origin: 'terminal' }), membros)).toBe('criada por Bruno pelo terminal (nobre team)'))
})
