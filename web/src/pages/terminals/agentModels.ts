export interface ModelOption {
  value: string
  label: string
}

export type EffortLevel = '' | 'low' | 'medium' | 'high'

export const EFFORT_OPTIONS: Array<{ value: EffortLevel; label: string }> = [
  { value: '', label: 'Padrão' },
  { value: 'low', label: 'Baixo (mais rápido)' },
  { value: 'medium', label: 'Médio' },
  { value: 'high', label: 'Alto (mais profundo)' },
]

const AGENT_MODELS: Record<string, ModelOption[]> = {
  claude: [
    { value: '', label: 'Padrão do agente' },
    { value: 'cheapest', label: 'Mais barato (Haiku)' },
    { value: 'haiku', label: 'Claude Haiku' },
    { value: 'sonnet', label: 'Claude Sonnet' },
    { value: 'opus', label: 'Claude Opus' },
  ],
  codex: [
    { value: '', label: 'Padrão do agente' },
    { value: 'cheapest', label: 'Mais barato (Codex Mini)' },
    { value: 'gpt-5.1-codex-mini', label: 'GPT-5.1 Codex Mini' },
    { value: 'gpt-5.1-codex', label: 'GPT-5.1 Codex' },
    { value: 'o3', label: 'o3' },
  ],
  agy: [
    { value: '', label: 'Padrão do agente' },
    { value: 'cheapest', label: 'Mais barato (Flash)' },
    { value: 'flash', label: 'Flash' },
    { value: 'pro', label: 'Pro' },
  ],
  kiro: [
    { value: '', label: 'Padrão do agente' },
  ],
}

export function modelsForAgent(agent: string): ModelOption[] {
  return AGENT_MODELS[agent] ?? [{ value: '', label: 'Padrão do agente' }]
}

export function supportsEffort(agent: string): boolean {
  return agent === 'claude' || agent === 'codex'
}

export function supportsLiveModelSwitch(agent: string): boolean {
  return agent === 'claude'
}

export function resolveLiveModel(agent: string, value: string): string {
  if (value !== 'cheapest') return value
  switch (agent) {
    case 'claude': return 'haiku'
    case 'codex': return 'gpt-5.1-codex-mini'
    case 'agy': return 'flash'
    default: return ''
  }
}
