import '@testing-library/jest-dom/vitest'
import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import type { TerminalInfo } from '../../api/terminals'
import { ActivityBadge } from './ActivityBadge'
import { markSeen, resetSeen } from './activity'

const term = (o: Partial<TerminalInfo> = {}): TerminalInfo => ({
  id: 't1', card_key: 'NAC-7', agent: 'claude', origin: 'cockpit', title: '', pid: 1,
  started_at: '2026-12-09T10:00:00Z', ended_at: null, exit_code: null, cols: 80, rows: 24, clients: 1, ...o,
})

beforeEach(() => resetSeen())

describe('ActivityBadge', () => {
  it.each([
    ['implementando', 'Implementando'],
    ['aguardando', 'Aguardando você'],
    ['concluido', 'Concluído'],
  ] as const)('%s mostra texto e ícone aria-hidden dentro de um role=status', (activity, text) => {
    render(<ActivityBadge t={term({ activity })} />)
    const s = screen.getByRole('status')
    expect(s).toHaveTextContent(text)
    const icon = s.querySelector('[data-activity-icon]')
    expect(icon).not.toBeNull()
    expect(icon).toHaveAttribute('aria-hidden', 'true')
  })

  it('sem estado não renderiza nada', () => {
    const { container } = render(<ActivityBadge t={term()} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('label entra no texto acessível, só para leitor de tela', () => {
    render(<ActivityBadge t={term({ activity: 'aguardando' })} label="NAC-7" />)
    expect(screen.getByRole('status')).toHaveTextContent('Terminal NAC-7: Aguardando você')
  })

  it('o texto existe independente da cor (nunca só cor)', () => {
    render(<ActivityBadge t={term({ activity: 'implementando' })} compact />)
    const s = screen.getByRole('status')
    expect(s.textContent).toContain('Implementando')
    expect(s.querySelector('svg')).not.toBeNull()
  })

  it('concluído já visitado esmaece mas mantém ícone e texto', () => {
    const t = term({ activity: 'concluido', activity_at: '2026-12-09T12:00:00Z' })
    render(<ActivityBadge t={t} />)
    const s = screen.getByRole('status')
    expect(s).not.toHaveStyle({ opacity: '0.55' })
    act(() => markSeen('t1', Date.parse('2026-12-09T12:00:01Z')))
    expect(screen.getByRole('status')).toHaveStyle({ opacity: '0.55' })
    expect(screen.getByRole('status')).toHaveTextContent('Concluído')
    expect(screen.getByRole('status').querySelector('svg')).not.toBeNull()
  })

  it('aguardando nunca esmaece, mesmo visitado', () => {
    const t = term({ activity: 'aguardando', activity_at: '2026-12-09T12:00:00Z' })
    render(<ActivityBadge t={t} />)
    act(() => markSeen('t1', Date.parse('2026-12-09T12:00:01Z')))
    expect(screen.getByRole('status')).not.toHaveStyle({ opacity: '0.55' })
  })
})
