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
    { value: 'cheapest', label: 'Mais barato (GPT-6 Luna)' },
    { value: 'gpt-6.3-astra', label: 'GPT-6.3 Astra' },
    { value: 'gpt-6.2-astra', label: 'GPT-6.2 Astra' },
    { value: 'gpt-6.2-sol', label: 'GPT-6.2 Sol' },
    { value: 'gpt-6.1-sol', label: 'GPT-6.1 Sol' },
    { value: 'gpt-6.1-terra', label: 'GPT-6.1 Terra' },
    { value: 'gpt-6-luna', label: 'GPT-6 Luna' },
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
    case 'codex': return 'gpt-6-luna'
    case 'agy': return 'flash'
    default: return ''
  }
}
