import { describe, expect, it } from 'vitest'
import type { Card, Memory } from '../../api/types'
import type { TerminalInfo } from '../../api/terminals'
import { columnCards, columnMemories, isRun, nextActive, panelStrip, tabLabel, tabStrip } from './panelModel'

const card = (o: Partial<Card>) => ({ id: 1, key: 'NAC-1', title: 'T', column: 'em_andamento', updated_at: '2026-11-20T10:00:00Z', ...o }) as Card
const mem = (o: Partial<Memory>) => ({ id: 1, project_id: null, rule: 'regra', do: 'fazer', status: 'ativa', ...o }) as Memory

describe('columnCards', () => {
  it('o card do terminal vem primeiro, depois por atualização; concluído fora', () => {
    const cs = [
      card({ id: 1, key: 'NAC-1', updated_at: '2026-11-20T10:00:00Z' }),
      card({ id: 2, key: 'NAC-2', updated_at: '2026-11-25T10:00:00Z' }),
      card({ id: 3, key: 'NAC-3', updated_at: '2026-11-01T10:00:00Z' }),
      card({ id: 4, key: 'NAC-4', column: 'concluido' }),
    ]
    expect(columnCards(cs, 'NAC-3', '').map((c) => c.key)).toEqual(['NAC-3', 'NAC-2', 'NAC-1'])
  })
  it('busca sem acento e sem corte', () => {
    const cs = Array.from({ length: 60 }, (_, i) => card({ id: i, key: 'NAC-' + i, title: 'Ação ' + i }))
    expect(columnCards(cs, '', 'acao')).toHaveLength(60)
    expect(columnCards(cs, '', 'zzz')).toHaveLength(0)
  })
})

describe('columnMemories', () => {
  it('só ativas; sem projeto só as globais', () => {
    const ms = [mem({ id: 1 }), mem({ id: 2, status: 'candidata' }), mem({ id: 3, project_id: 5 })]
    expect(columnMemories(ms, null, '').map((m) => m.id)).toEqual([1])
    const project = { id: 5, name: 'p', path: '/p', capture: true, base_branch: 'main', parent_id: null, kind: 'repo' as const }
    expect(columnMemories(ms, project, '').map((m) => m.id)).toEqual([1, 3])
  })
})

describe('isRun', () => {
  it('reconhece nobre run', () => {
    expect(isRun({ origin: 'nobre run' } as TerminalInfo)).toBe(true)
    expect(isRun({ origin: 'cockpit' } as TerminalInfo)).toBe(false)
  })
})

describe('tabLabel', () => {
  const t = (o: Partial<TerminalInfo>) => ({ id: 'a', title: 'claude', agent: 'claude', card_key: '', dir: '/x/api', ...o }) as TerminalInfo
  it('título do usuário vence', () => expect(tabLabel(t({ title: 'Revisar PR' }), 'NAC-7', 'P')).toBe('Revisar PR'))
  it('cai para agente · card/projeto/pasta', () => {
    expect(tabLabel(t({}), 'NAC-7', '')).toBe('Claude Code · NAC-7')
    expect(tabLabel(t({}), '', 'Cockpit')).toBe('Claude Code · Cockpit')
    expect(tabLabel(t({}), '', '')).toBe('Claude Code · api')
    expect(tabLabel(t({ dir: undefined }), '', '')).toBe('Claude Code')
  })
})

describe('tabStrip', () => {
  const ts = (...ids: string[]) => ids.map((id) => ({ id }) as TerminalInfo)
  it('inclui o ativo que o filtro tirou', () => {
    expect(tabStrip(ts('a', 'c'), ts('a', 'b', 'c'), 'b').map((t) => t.id)).toEqual(['a', 'b', 'c'])
    expect(tabStrip(ts('a'), ts('a', 'b'), 'b').map((t) => t.id)).toEqual(['a', 'b'])
  })
  it('não duplica o ativo visível', () => {
    expect(tabStrip(ts('a', 'b'), ts('a', 'b', 'c'), 'b').map((t) => t.id)).toEqual(['a', 'b'])
  })
  it('ativo desconhecido não muda nada', () => expect(tabStrip(ts('a'), ts('a'), 'z').map((t) => t.id)).toEqual(['a']))
  it('panelStrip: ativo fora da grade da aba atual entra no fim', () => {
    const [z] = ts('z')
    expect(panelStrip(ts('a', 'b'), ts('a', 'b'), z).map((t) => t.id)).toEqual(['a', 'b', 'z'])
    expect(panelStrip([], [], z).map((t) => t.id)).toEqual(['z'])
    expect(panelStrip(ts('a', 'c'), ts('a', 'b', 'c'), ts('b')[0]).map((t) => t.id)).toEqual(['a', 'b', 'c'])
  })
})

describe('nextActive', () => {
  it('direita, depois esquerda, depois null', () => {
    expect(nextActive(['a', 'b', 'c'], 'b', new Set(['a', 'c']))).toBe('c')
    expect(nextActive(['a', 'b', 'c'], 'b', new Set(['a']))).toBe('a')
    expect(nextActive(['a', 'b', 'c'], 'b', new Set())).toBeNull()
  })
})
