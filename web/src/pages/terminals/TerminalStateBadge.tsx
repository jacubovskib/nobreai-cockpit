import type { CSSProperties } from 'react'
import type { Company } from '../../api/types'
import { hexToRgba, spaceColor } from '../../app/spaceColor'
import { ACTIVITY_META, type TerminalActivity } from './terminalActivity'

export function TerminalStateBadge({
  state,
  compact = false,
  title,
}: {
  state: TerminalActivity
  compact?: boolean
  title?: string
}) {
  const m = ACTIVITY_META[state]
  const style: CSSProperties = {
    display: 'inline-flex',
    alignItems: 'center',
    gap: 5,
    padding: compact ? '1px 6px' : '2px 8px',
    borderRadius: 999,
    fontSize: compact ? 11 : 11.5,
    fontWeight: state === 'waiting' || state === 'done' ? 600 : 500,
    lineHeight: 1.4,
    color: m.color,
    background: m.bg,
    border: `1px solid ${m.border}`,
    whiteSpace: 'nowrap',
    flexShrink: 0,
  }

  return (
    <span
      data-terminal-state={state}
      title={title ?? m.label}
      style={style}
    >
      {state === 'working' ? (
        <svg
          width="10"
          height="10"
          viewBox="0 0 12 12"
          fill="none"
          aria-hidden="true"
          className="term-dot-working"
        >
          <circle cx="6" cy="6" r="4.5" stroke={m.color} strokeOpacity="0.3" strokeWidth="1.8" />
          <path d="M6 1.5A4.5 4.5 0 0 1 10.5 6" stroke={m.color} strokeWidth="1.8" strokeLinecap="round" />
        </svg>
      ) : state === 'done' ? (
        <span aria-hidden="true" style={{ fontSize: 10, lineHeight: 1 }}>✓</span>
      ) : (
        <span
          aria-hidden="true"
          className={state === 'waiting' ? 'term-dot-waiting' : undefined}
          style={{
            width: 6,
            height: 6,
            borderRadius: '50%',
            background: m.color,
            flexShrink: 0,
          }}
        />
      )}
      <span>{compact ? m.shortLabel : m.label}</span>
    </span>
  )
}

export function SpaceBadge({
  company,
  compact = false,
}: {
  company: Company | null | undefined
  compact?: boolean
}) {
  const color = spaceColor(company)
  if (!company || !color) return null
  return (
    <span
      data-space-badge={company.name}
      title={`Espaço: ${company.name}`}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        gap: 5,
        padding: compact ? '1px 6px' : '2px 7px',
        borderRadius: 999,
        fontSize: compact ? 11 : 11.5,
        fontWeight: 500,
        color,
        background: hexToRgba(color, 0.14),
        border: `1px solid ${hexToRgba(color, 0.42)}`,
        whiteSpace: 'nowrap',
        flexShrink: 0,
      }}
    >
      <span aria-hidden="true" style={{ width: 6, height: 6, borderRadius: '50%', background: color, flexShrink: 0 }} />
      <span>{company.name}</span>
    </span>
  )
}
