import { describe, expect, it } from 'vitest'
import { modelsForAgent, resolveLiveModel } from './agentModels'

describe('modelos do Codex', () => {
  const values = modelsForAgent('codex').map((m) => m.value)
  it('lista os modelos atuais e não os antigos', () => {
    expect(values).toEqual(['', 'cheapest', 'gpt-6.3-astra', 'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6.1-sol', 'gpt-6.1-terra', 'gpt-6-luna'])
    expect(values).not.toContain('gpt-5.1-codex')
    expect(modelsForAgent('codex').find((m) => m.value === 'cheapest')?.label).toBe('Mais barato (GPT-6 Luna)')
  })
  it('o mais barato resolve para o mesmo id do backend', () => {
    expect(resolveLiveModel('codex', 'cheapest')).toBe('gpt-6-luna')
    expect(resolveLiveModel('codex', 'gpt-6.2-sol')).toBe('gpt-6.2-sol')
  })
})
