import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Card, Project } from '../../api/types'
import { OTHER, cardsForProject, createTerminal } from './newTerminalModel'

const proj = (id: number, parent_id: number | null = null): Project => ({ id, name: 'p' + id, path: '/w/' + id, capture: true, base_branch: 'main', parent_id, kind: 'repo' })
const card = (key: string, project_id: number, column: string, updated_at: string) => ({ key, project_id, column, updated_at, title: key }) as unknown as Card

describe('cardsForProject', () => {
  it('inclui os filhos, exclui concluídos e ordena pelo mais recente', () => {
    const projects = [proj(1), proj(2, 1), proj(3)]
    const cards = [
      card('A', 1, 'backlog', '2026-01-01T00:00:00Z'),
      card('B', 2, 'em_andamento', '2026-03-01T00:00:00Z'),
      card('C', 1, 'concluido', '2026-04-01T00:00:00Z'),
      card('D', 3, 'backlog', '2026-05-01T00:00:00Z'),
    ]
    expect(cardsForProject(cards, projects, 1).map((c) => c.key)).toEqual(['B', 'A'])
  })
  it('OTHER é "outra"', () => expect(OTHER).toBe('outra'))
})

describe('createTerminal', () => {
  afterEach(() => vi.unstubAllGlobals())
  const stub = (body: unknown, status = 200) => {
    const f = vi.fn(async () => new Response(JSON.stringify(body), { status }))
    vi.stubGlobal('fetch', f)
    return f
  }
  const sent = (f: ReturnType<typeof stub>) => {
    const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit]
    return { url, method: init.method, body: JSON.parse(String(init.body)) }
  }

  it('sem card cria pelo POST /api/terminals', async () => {
    const f = stub({ id: 't9' }, 201)
    await expect(createTerminal({ agent: 'claude', dir: '/w/1', cardKey: '' })).resolves.toBe('t9')
    expect(sent(f)).toEqual({ url: '/api/terminals', method: 'POST', body: { agent: 'claude', dir: '/w/1' } })
  })
  it('com card usa o continue em background', async () => {
    const f = stub({ terminal_id: 't7' })
    await expect(createTerminal({ agent: 'codex', dir: '/w/1', cardKey: 'NAC-3' })).resolves.toBe('t7')
    expect(sent(f)).toEqual({ url: '/api/cards/NAC-3/continue', method: 'POST', body: { agent: 'codex', mode: 'background' } })
  })
  it('com force reenvia force: true', async () => {
    const f = stub({ terminal_id: 't7' })
    await createTerminal({ agent: 'codex', dir: '/w/1', cardKey: 'NAC-3', force: true })
    expect(sent(f).body).toEqual({ agent: 'codex', mode: 'background', force: true })
  })
  it('envia title aparado nas duas rotas e omite vazio', async () => {
    let f = stub({ id: 't9' }, 201)
    await createTerminal({ agent: 'claude', dir: '/w/1', cardKey: '', title: '  Revisar  ' })
    expect(sent(f).body).toEqual({ agent: 'claude', dir: '/w/1', title: 'Revisar' })
    f = stub({ terminal_id: 't7' })
    await createTerminal({ agent: 'claude', dir: '/w/1', cardKey: 'NAC-3', title: ' X ' })
    expect(sent(f).body).toEqual({ agent: 'claude', mode: 'background', title: 'X' })
    f = stub({ id: 't9' }, 201)
    await createTerminal({ agent: 'claude', dir: '/w/1', cardKey: '', title: '   ' })
    expect(sent(f).body).toEqual({ agent: 'claude', dir: '/w/1' })
  })
  it('continue sem terminal_id vira erro', async () => {
    stub({})
    await expect(createTerminal({ agent: 'claude', dir: '/w/1', cardKey: 'NAC-3' })).rejects.toThrow('O agente abriu fora do Cockpit.')
  })
})
