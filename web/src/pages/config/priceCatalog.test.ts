import { describe, expect, it } from 'vitest'
import { baseModel, matchesOfficial, officialPrice, OFFICIAL_PRICES, PRICE_SOURCES, toPrice } from './priceCatalog'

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

  it('preços da OpenAI: ids do Codex chegam puros e não perdem pedaço', () => {
    expect(baseModel('gpt-6-luna')).toBe('gpt-6-luna')
    expect(baseModel('gpt-6.3-astra')).toBe('gpt-6.3-astra')
    expect(officialPrice('gpt-6.3-astra')).toMatchObject({ input: 8, output: 40, cacheWrite: 10, cacheRead: 0.4, provider: 'OpenAI' })
    expect(officialPrice('gpt-6-luna')).toMatchObject({ input: 0.1, output: 0.5, cacheWrite: 0.125, cacheRead: 0.01, provider: 'OpenAI' })
  })

  it('todo item da OpenAI tem escrita e leitura de cache', () => {
    const openai = Object.values(OFFICIAL_PRICES).filter((p) => p.provider === 'OpenAI')
    expect(openai).toHaveLength(11)
    for (const p of openai) {
      expect(p.cacheWrite).not.toBeNull()
      expect(p.cacheRead).not.toBeNull()
    }
    expect(PRICE_SOURCES.OpenAI).toBe('https://developers.openai.com/api/docs/pricing')
  })
})
