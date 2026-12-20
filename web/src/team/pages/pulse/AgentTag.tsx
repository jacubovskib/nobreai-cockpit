import { agente } from '../../ui'

// Tom do agente por classe (as cores ficam em pulse.css, com os tokens do tema).
function tom(a: string) {
  const s = a.toLowerCase()
  if (s.includes('claude')) return 'claude'
  if (s.includes('codex')) return 'codex'
  if (s.includes('kiro')) return 'kiro'
  if (s.includes('agy') || s.includes('antigravity')) return 'agy'
  return 'outro'
}

// Selo com o nome do agente de uma sessão; sem agente não mostra nada.
export function AgentTag({ agent }: { agent: string }) {
  const ag = agente(agent)
  if (!ag) return null
  return <span className={`team-pulse-agent team-pulse-agent-${tom(agent)}`}><span aria-hidden="true" className="team-pulse-agent-dot" />{ag.nome}</span>
}
