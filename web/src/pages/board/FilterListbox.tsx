import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'

export interface ListboxOption {
  value: string
  label: string
  icon?: ReactNode
  count?: number
}

export function FilterListbox({
  label, ariaLabel, options, selected, onChange, single = false,
}: {
  label: string
  ariaLabel?: string
  options: ListboxOption[]
  selected: string[]
  onChange: (next: string[]) => void
  single?: boolean
}) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false) }
    const onClick = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onClick)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onClick)
    }
  }, [open])

  const active = selected.length > 0
  const selectedLabel = selected.length === 1
    ? options.find((o) => o.value === selected[0])?.label ?? selected[0]
    : `${selected.length}`

  const toggle = (val: string) => {
    if (single) {
      onChange(selected[0] === val ? [] : [val])
      setOpen(false)
      return
    }
    if (selected.includes(val)) onChange(selected.filter((v) => v !== val))
    else onChange([...selected, val])
  }

  return (
    <div ref={ref} style={{ position: 'relative', display: 'inline-flex' }}>
      <button
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel ?? `Filtrar por ${label.toLowerCase()}`}
        onClick={() => setOpen((o) => !o)}
        style={{
          display: 'inline-flex', alignItems: 'center', gap: 6, minHeight: 34, padding: '0 10px',
          borderRadius: 8, font: 'inherit', fontSize: 12.5, cursor: 'pointer',
          background: active ? '#222836' : 'var(--surface)',
          color: active ? '#fff' : '#C3C8D2',
          border: `1px solid ${active ? '#4E6AA8' : '#2E333E'}`,
        }}
      >
        <span>{label}</span>
        {active && (
          <span
            style={{
              fontSize: 11, fontWeight: 600, padding: '0 6px', borderRadius: 999,
              background: '#2F4578', color: '#E8F0FF', maxWidth: 110, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
            }}
          >
            {selectedLabel}
          </span>
        )}
        <span aria-hidden="true" style={{ fontSize: 10, color: 'var(--text-2)' }}>▾</span>
      </button>

      {open && (
        <div
          style={{
            position: 'absolute', left: 0, top: 'calc(100% + 6px)', zIndex: 35,
            minWidth: 210, maxWidth: 280, borderRadius: 10, background: 'var(--surface)',
            border: '1px solid #323744', boxShadow: '0 14px 36px rgba(0,0,0,0.45)',
            display: 'flex', flexDirection: 'column', overflow: 'hidden',
          }}
        >
          <div
            role="listbox"
            aria-label={label}
            aria-multiselectable={!single || undefined}
            className="scroll-list"
            style={{ maxHeight: 240, overflowY: 'auto', padding: 6, display: 'flex', flexDirection: 'column', gap: 2 }}
          >
            {options.length === 0 ? (
              <span style={{ padding: '6px 8px', fontSize: 12.5, color: 'var(--text-2)' }}>Nenhuma opção</span>
            ) : options.map((opt) => {
              const isSelected = selected.includes(opt.value)
              return (
                <div
                  key={opt.value}
                  role="option"
                  tabIndex={0}
                  aria-selected={isSelected}
                  onClick={() => toggle(opt.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      toggle(opt.value)
                    }
                  }}
                  style={{
                    display: 'flex', alignItems: 'center', gap: 8, padding: '6px 8px', borderRadius: 6,
                    fontSize: 12.5, cursor: 'pointer',
                    background: isSelected ? '#232A3A' : 'transparent',
                    color: isSelected ? '#fff' : 'var(--text)',
                  }}
                >
                  <span
                    aria-hidden="true"
                    style={{
                      width: 14, height: 14, borderRadius: single ? '50%' : 4, flexShrink: 0,
                      border: `1px solid ${isSelected ? '#6B8FD6' : '#4A505D'}`,
                      background: isSelected ? '#3987E5' : 'transparent',
                      display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                      fontSize: 10, color: '#fff',
                    }}
                  >
                    {isSelected ? '✓' : ''}
                  </span>
                  {opt.icon}
                  <span style={{ flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{opt.label}</span>
                  {opt.count != null && (
                    <span className="mono" style={{ fontSize: 11, color: 'var(--text-2)' }}>{opt.count}</span>
                  )}
                </div>
              )
            })}
          </div>
          {active && (
            <div style={{ padding: '6px 8px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end' }}>
              <button
                type="button"
                onClick={() => { onChange([]); setOpen(false) }}
                style={{
                  background: 'none', border: 0, color: '#9BB8F3', font: 'inherit', fontSize: 12, cursor: 'pointer', padding: '2px 4px',
                }}
              >
                Limpar
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
