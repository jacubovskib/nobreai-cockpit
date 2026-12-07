import { agentInfo } from './agents'

// Ícone de cada agente, desenhado na cor dele. Agente desconhecido cai no
// círculo cheio que os terminais usavam antes.
export function AgentIcon({ agent, size = 14 }: { agent: string; size?: number }) {
  const { color } = agentInfo(agent)
  const common = { width: size, height: size, viewBox: '0 0 24 24', 'aria-hidden': true as const, 'data-agent-icon': agent, style: { flex: 'none' } }
  switch (agent) {
    case 'claude':
      // Estrela de raios (marca do Claude).
      return (
        <svg {...common}>
          <g stroke={color} strokeWidth="2.6" strokeLinecap="round">
            {Array.from({ length: 8 }, (_, i) => {
              const a = (i * Math.PI) / 4
              return <line key={i} x1={12 + Math.cos(a) * 3} y1={12 + Math.sin(a) * 3} x2={12 + Math.cos(a) * 10} y2={12 + Math.sin(a) * 10} />
            })}
          </g>
        </svg>
      )
    case 'agy':
      // Arco em "A" (Antigravity).
      return (
        <svg {...common}>
          <path d="M3 21 C6 13 8.5 3 12 3 C15.5 3 18 13 21 21" fill="none" stroke={color} strokeWidth="2.8" strokeLinecap="round" />
          <path d="M8.2 15 C10.6 13.6 13.4 13.6 15.8 15" fill="none" stroke={color} strokeWidth="2.2" strokeLinecap="round" />
        </svg>
      )
    case 'kiro':
      // Fantasminha (Kiro).
      return (
        <svg {...common}>
          <path d="M5 21 V11 a7 7 0 0 1 14 0 V21 l-2.33 -2 -2.33 2 -2.34 -2 -2.33 2 -2.34 -2 Z" fill={color} />
          <circle cx="9.5" cy="11" r="1.5" fill="var(--bg, #0F1115)" />
          <circle cx="14.5" cy="11" r="1.5" fill="var(--bg, #0F1115)" />
        </svg>
      )
    case 'codex':
      // Prompt de terminal (Codex).
      return (
        <svg {...common}>
          <rect x="2.5" y="4" width="19" height="16" rx="4" fill="none" stroke={color} strokeWidth="2.2" />
          <path d="M7 10 l3 2.5 -3 2.5 M12.5 15.5 h4.5" fill="none" stroke={color} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      )
    default:
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="6" fill={color} />
        </svg>
      )
  }
}
