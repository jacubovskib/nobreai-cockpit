import { QueryClient } from '@tanstack/react-query'
import { createInvalidator } from './useStream'

describe('createInvalidator', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  function setup() {
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    return { qc, spy, inv: createInvalidator(qc, 250) }
  }
  const keysOf = (spy: ReturnType<typeof setup>['spy']) =>
    spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])

  it('junta eventos do mesmo kind numa invalidação depois de 250 ms', () => {
    const { spy, inv } = setup()
    inv.push('prompts')
    inv.push('prompts')
    vi.advanceTimersByTime(200)
    inv.push('prompts')
    expect(spy).not.toHaveBeenCalled()
    vi.advanceTimersByTime(50)
    expect(keysOf(spy)).toEqual(['prompts', 'continue-preview'])
    vi.advanceTimersByTime(1000)
    expect(spy).toHaveBeenCalledTimes(2)
  })

  it('kinds diferentes não se juntam', () => {
    const { spy, inv } = setup()
    inv.push('prompts')
    inv.push('cards')
    vi.advanceTimersByTime(250)
    expect(keysOf(spy)).toEqual(['prompts', 'continue-preview', 'cards', 'card', 'continue-preview', 'overview', 'events', 'worktrees', 'terminals'])
  })

  it('cancel descarta o que estava pendente', () => {
    const { spy, inv } = setup()
    inv.push('cards')
    inv.cancel()
    vi.advanceTimersByTime(1000)
    expect(spy).not.toHaveBeenCalled()
  })
})

describe('kind plan', () => {
  it('invalida o painel do plano, o overview (alerta) e a conta ativa de empresas e contas', async () => {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    invalidateForKind(qc, 'plan')
    expect(spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])).toEqual(['plan', 'overview', 'companies', 'accounts', 'account-options'])
  })

  it('kind accounts também invalida plan e overview', async () => {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    invalidateForKind(qc, 'accounts')
    expect(spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])).toEqual(['accounts', 'plan', 'overview', 'platform-accounts', 'account-options'])
  })
})

describe('prévia do Continuar', () => {
  it.each(['cards', 'prompts'])('o kind %s invalida a prévia do Continuar', async (kind) => {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    invalidateForKind(qc, kind)
    expect(spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])).toContain('continue-preview')
  })
})

describe('kind context', () => {
  it('só usage invalida o contexto; sessions (a cada hook) não', async () => {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    const keys = () => spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])
    invalidateForKind(qc, 'sessions')
    expect(keys()).not.toContain('context')
    spy.mockClear()
    invalidateForKind(qc, 'usage')
    expect(keys()).toContain('context')
  })
})

describe('kinds do RTK', () => {
  async function keysFor(kind: string) {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    invalidateForKind(qc, kind)
    return spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])
  }

  it('usage atualiza só a economia, não o estado nem a prévia', async () => {
    const keys = await keysFor('usage')
    expect(keys).toContain('rtk-savings')
    expect(keys).not.toContain('rtk')
  })

  it('config atualiza o estado e a economia', async () => {
    const keys = await keysFor('config')
    expect(keys).toEqual(expect.arrayContaining(['rtk', 'rtk-savings', 'memories']))
  })

  it('integration atualiza o estado (hook removido fora do Cockpit)', async () => {
    expect(await keysFor('integration')).toContain('rtk')
  })
})

describe('medidor de contexto ao vivo', () => {
  it('usage, sessions e config invalidam context-live e session-context', async () => {
    const { invalidateForKind } = await import('./useStream')
    for (const kind of ['usage', 'sessions', 'config']) {
      const qc = new QueryClient()
      const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
      invalidateForKind(qc, kind)
      const keys = spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])
      expect(keys).toEqual(expect.arrayContaining(['context-live', 'session-context']))
    }
  })
})

describe('kind knowledge', () => {
  async function keysFor(kind: string) {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    invalidateForKind(qc, kind)
    return spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])
  }

  it('knowledge invalida só o Second Brain', async () => {
    expect(await keysFor('knowledge')).toEqual(['knowledge'])
  })

  it('config também invalida o Second Brain (o agente que responde muda com a configuração)', async () => {
    expect(await keysFor('config')).toContain('knowledge')
  })
})

describe('kind cards e terminals', () => {
  it('cards invalida também os terminais (pergunta respondida pelo sync do time); terminals invalida terminais e opções de conta', async () => {
    const { invalidateForKind } = await import('./useStream')
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
    invalidateForKind(qc, 'cards')
    expect(spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])).toContain('terminals')
    spy.mockClear()
    invalidateForKind(qc, 'terminals')
    expect(spy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])).toEqual(['terminals', 'account-options'])
  })
})

it('kind trello invalida só o estado do Trello', async () => {
  const { invalidateForKind } = await import('./useStream')
  const qc = new QueryClient()
  const spy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()
  invalidateForKind(qc, 'trello')
  expect(spy.mock.calls.map((c) => c[0])).toEqual([{ queryKey: ['trello'] }])
})
