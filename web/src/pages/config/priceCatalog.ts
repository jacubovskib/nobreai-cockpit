import type { Price } from '../../api/types'

// Preços públicos por milhão de tokens (US$), da documentação de cada
// provider, consultados em 2026-12-04. Cache (escrita) é o de 5 minutos; o
// Haiku 5.5 usa a faixa de prompts até 100 mil tokens.
export interface OfficialPrice {
  input: number
  output: number
  cacheWrite: number | null
  cacheRead: number | null
  provider: 'Anthropic' | 'Google'
}

export const PRICE_SOURCES: Record<OfficialPrice['provider'], string> = {
  Anthropic: 'https://claude.com/pricing#api',
  Google: 'https://ai.google.dev/gemini-api/docs/pricing',
}

export const OFFICIAL_PRICES: Record<string, OfficialPrice> = {
  'claude-fable-5-2': { input: 8, output: 40, cacheWrite: 10, cacheRead: 0.2, provider: 'Anthropic' },
  'claude-opus-5-5': { input: 4, output: 20, cacheWrite: 5, cacheRead: 0.2, provider: 'Anthropic' },
  'claude-sonnet-5-5': { input: 2, output: 10, cacheWrite: 2.5, cacheRead: 0.1, provider: 'Anthropic' },
  'claude-haiku-5-5': { input: 0.1, output: 0.5, cacheWrite: 0.125, cacheRead: 0.01, provider: 'Anthropic' },
  'gemini-4-neon': { input: 3, output: 15, cacheWrite: 3.75, cacheRead: 0.15, provider: 'Google' },
}

// O Antigravity grava o modelo com o esforço no nome (claude-opus-5-5-medium,
// gemini-4-neon-high) e o Claude Code pode trazer [1m] ou data no fim: o preço
// é o do modelo base.
export function baseModel(model: string): string {
  return model
    .trim()
    .toLowerCase()
    .replace(/\[1m\]$/, '')
    .replace(/-(minimal|low|medium|high|xhigh|max)$/, '')
    .replace(/-\d{8}$/, '')
}

export function officialPrice(model: string): OfficialPrice | undefined {
  return OFFICIAL_PRICES[baseModel(model)]
}

export function toPrice(model: string, o: OfficialPrice): Price {
  return { model, input_per_m: o.input, output_per_m: o.output, cache_write_per_m: o.cacheWrite, cache_read_per_m: o.cacheRead }
}

// matchesOfficial diz se o preço gravado é igual ao oficial.
export function matchesOfficial(p: Price | undefined, o: OfficialPrice): boolean {
  return !!p && p.input_per_m === o.input && p.output_per_m === o.output && (p.cache_write_per_m ?? null) === o.cacheWrite && (p.cache_read_per_m ?? null) === o.cacheRead
}
