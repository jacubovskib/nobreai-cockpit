import { afterEach, describe, expect, it, vi } from 'vitest'
import { customTitle, removeTerminal, type TerminalInfo } from './terminals'

const t = (o: Partial<TerminalInfo>) => ({ id: 'a', title: 'claude', agent: 'claude', card_key: '', ...o }) as TerminalInfo

describe('customTitle', () => {
  it('ignora o automático', () => {
    expect(customTitle(t({ title: 'NAC-7', card_key: 'NAC-7' }))).toBe('')
    expect(customTitle(t({ title: 'claude' }))).toBe('')
    expect(customTitle(t({ title: 'Revisar PR' }))).toBe('Revisar PR')
  })
})

describe('removeTerminal', () => {
  afterEach(() => vi.unstubAllGlobals())
  it('manda DELETE com remove=1', async () => {
    const f = vi.fn(async () => new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', f)
    await removeTerminal('a/b')
    const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/terminals/a%2Fb?remove=1')
    expect(init.method).toBe('DELETE')
  })
})
