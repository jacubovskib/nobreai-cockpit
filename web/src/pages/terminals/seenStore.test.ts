import { SEEN_KEY, loadSeen, saveSeen } from './seenStore'

const mem = (init?: string) => {
  let v: string | null = init ?? null
  return { getItem: () => v, setItem: (_k: string, x: string) => { v = x }, value: () => v }
}

describe('seenStore', () => {
  it('grava e lê o "já vi" por terminal', () => {
    const s = mem()
    saveSeen({ a: 10, b: 20 }, undefined, s)
    expect(loadSeen(s)).toEqual({ a: 10, b: 20 })
  })

  it('grava só os terminais que ainda existem', () => {
    const s = mem()
    saveSeen({ a: 10, b: 20 }, ['b'], s)
    expect(loadSeen(s)).toEqual({ b: 20 })
  })

  it('ignora dado corrompido ou de outro formato', () => {
    expect(loadSeen(mem('{nao é json'))).toEqual({})
    expect(loadSeen(mem('[1,2]'))).toEqual({})
    expect(loadSeen(mem(JSON.stringify({ a: 'x', b: -1, c: 5 })))).toEqual({ c: 5 })
  })

  it('usa a chave própria', () => {
    expect(SEEN_KEY).toBe('nobre.terminais.vistos.v1')
  })
})
