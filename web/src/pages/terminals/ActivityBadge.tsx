import type { CSSProperties } from 'react'
import type { Activity, TerminalInfo } from '../../api/terminals'
import { ACTIVITY_TEXT, activityOf, isSeen, useSeen } from './activity'

const COLOR: Record<Activity, string> = {
  implementando: 'var(--text-2)',
  aguardando: 'var(--warn)',
  concluido: 'var(--ok)',
}

// Só para leitor de tela.
const hidden: CSSProperties = {
  position: 'absolute', width: 1, height: 1, margin: -1, padding: 0, overflow: 'hidden',
  clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap', border: 0,
}

// O giro some com prefers-reduced-motion (a regra mora em tokens.css).
function Icon({ a }: { a: Activity }) {
  const common = { width: 12, height: 12, viewBox: '0 0 24 24', 'aria-hidden': true as const, 'data-activity-icon': a, style: { flex: 'none' } }
  switch (a) {
    case 'implementando':
      return (
        <svg {...common} className="activity-spin" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round">
          <path d="M12 3a9 9 0 1 0 9 9" />
        </svg>
      )
    case 'aguardando':
      return (
        <svg {...common} fill="currentColor"><circle cx="12" cy="12" r="6" /><circle cx="12" cy="12" r="10" fill="none" stroke="currentColor" strokeWidth="2" /></svg>
      )
    case 'concluido':
      return (
        <svg {...common} fill="none" stroke="currentColor" strokeWidth="3.5" strokeLinecap="round" strokeLinejoin="round"><path d="M4 12.5l5 5L20 6.5" /></svg>
      )
  }
}

// ActivityBadge é o selo de estado do terminal: ícone e texto (nunca só cor),
// anunciado como role=status. label vira um prefixo só para leitor de tela.
// Sem estado, não renderiza nada.
export function ActivityBadge({ t, label, compact }: { t: TerminalInfo; label?: string; compact?: boolean }) {
  useSeen()
  const a = activityOf(t)
  if (!a) return null
  const dim = a === 'concluido' && isSeen(t)
  return (
    <span
      role="status"
      data-activity={a}
      style={{ position: 'relative', display: 'inline-flex', alignItems: 'center', gap: 4, color: COLOR[a], fontWeight: 600, fontSize: compact ? 12 : 13, opacity: dim ? 0.55 : 1 }}
    >
      <Icon a={a} />
      {label && <span style={hidden}>{`Terminal ${label}: `}</span>}
      <span>{ACTIVITY_TEXT[a]}</span>
    </span>
  )
}
