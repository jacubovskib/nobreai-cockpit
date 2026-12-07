import { describe, expect, it } from 'vitest'
import { baseModel, matchesOfficial, officialPrice, toPrice } from './priceCatalog'

describe('priceCatalog', () => {
  it('tira o esforço, o [1m] e a data do nome do modelo', () => {
    expect(baseModel('claude-opus-5-5-medium')).toBe('claude-opus-5-5')
    expect(baseModel('gemini-4-neon-high')).toBe('gemini-4-neon')
    expect(baseModel('claude-opus-5-5[1m]')).toBe('claude-opus-5-5')
    expect(baseModel('claude-sonnet-5-5-20261101')).toBe('claude-sonnet-5-5')
  })

  it('acha o preço oficial pelo modelo base e ignora modelo desconhecido', () => {
    expect(officialPrice('claude-opus-5-5-medium')).toMatchObject({ input: 4, output: 20, cacheWrite: 5, cacheRead: 0.2, provider: 'Anthropic' })
    expect(officialPrice('gemini-4-neon-high')).toMatchObject({ input: 3, output: 15, provider: 'Google' })
    expect(officialPrice('auto')).toBeUndefined()
  })

  it('compara o preço gravado com o oficial', () => {
    const o = officialPrice('claude-sonnet-5-5')!
    expect(matchesOfficial(toPrice('claude-sonnet-5-5', o), o)).toBe(true)
    expect(matchesOfficial({ ...toPrice('claude-sonnet-5-5', o), cache_write_per_m: 4 }, o)).toBe(false)
    expect(matchesOfficial(undefined, o)).toBe(false)
  })
})
