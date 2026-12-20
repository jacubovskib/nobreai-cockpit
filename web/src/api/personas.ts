import { get, post, put } from './client'

export const roles = { lead: 'Principal', arch: 'Arquitetura', engineer: 'Engenharia', qa: 'QA' }
export type Role = keyof typeof roles
export const cliProviders: Record<string, string> = {
  codex: 'Codex', claude: 'Claude Code', agy: 'Antigravity', kiro: 'Kiro',
}
export const apiProviders: Record<string, string> = {
  openai: 'OpenAI', anthropic: 'Anthropic', gemini: 'Google Gemini', azure: 'Azure OpenAI',
  ollama: 'Ollama', compatible: 'Compatível com OpenAI', litellm: 'LiteLLM',
}
export function providerLabel(provider: string) {
  if (cliProviders[provider]) return 'CLI · ' + cliProviders[provider]
  if (apiProviders[provider]) return 'API · ' + apiProviders[provider]
  return provider || 'Bloqueado'
}
export type Route = { allow_paid_fallback?: boolean; provider: string; model: string; account_id: number; capabilities?: string[] }
export type Profile = {
  name: string; role: Role; portrait?: string; mission?: string; instructions?: string
  budget_cents?: number; sources?: string[]; routes?: Record<string, Route[]>
}
export type Persona = Profile & { id: number; revision: number; active: boolean }
export type Check = { file: string; target: 'front' | 'back'; seconds: number }
export type Plan = {
  checks?: Check[]
  executable?: boolean; paths?: Record<string, string>
  hash: string; total?: number; over_budget: boolean
  steps: {
    id: string; account_id: number; name: string; title: string; provider: string; model: string; depends: string
    budget_cents?: number; candidates?: Route[]; alternatives?: string[]; gates?: string[]; issues?: string[]; estimate?: number
  }[]
}
export function personas(project: number) {
  const path = '/api/projects/' + project + '/personas'
  const request = () => ({ request_id: crypto.randomUUID(), project_id: project })
  return {
    list: () => get<Persona[]>(path),
    save: (profile: Profile, current?: Persona) => post<Persona>(current ? '/api/personas/' + current.id + '/versions' : path,
      { ...request(), profile, revision: current?.revision }),
    activate: (v: Persona, active?: Persona) => put(path + '/' + v.role, { ...request(), id: v.id, revision: v.revision, expected_id: active?.id, expected_revision: active?.revision }),
    archive: (v: Persona) => post('/api/personas/' + v.id + '/archive', { ...request(), revision: v.revision }),
    preview: (card: string, options: object) => post<Plan>('/api/cards/' + encodeURIComponent(card) + '/plans', { ...request(), ...options }),
  }
}
