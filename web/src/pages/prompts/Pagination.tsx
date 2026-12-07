import type { CSSProperties } from 'react'
import { input, muted } from '../card/shared'

const pageBtn = (active = false): CSSProperties => ({
  display: 'inline-flex',
  alignItems: 'center',
  justifyContent: 'center',
  minWidth: 34,
  minHeight: 34,
  padding: '0 10px',
  borderRadius: 8,
  border: `1px solid ${active ? '#4E6AA8' : '#2E333E'}`,
  background: active ? '#222836' : 'transparent',
  color: active ? '#fff' : 'var(--text)',
  font: 'inherit',
  fontSize: 13,
  fontWeight: active ? 600 : 400,
  cursor: 'pointer',
})

function buildPages(current: number, total: number): (number | '…')[] {
  if (total <= 7) return Array.from({ length: total }, (_, i) => i + 1)
  const pages: (number | '…')[] = [1]
  const start = Math.max(2, current - 1)
  const end = Math.min(total - 1, current + 1)
  if (start > 2) pages.push('…')
  for (let i = start; i <= end; i++) pages.push(i)
  if (end < total - 1) pages.push('…')
  pages.push(total)
  return pages
}

export function Pagination({
  page,
  pageSize,
  total,
  onPageChange,
  onPageSizeChange,
  pageSizeOptions = [10, 20, 50],
  label = 'Paginação',
  itemLabel = 'itens',
}: {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
  onPageSizeChange?: (size: number) => void
  pageSizeOptions?: number[]
  label?: string
  itemLabel?: string
}) {
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, page), totalPages)
  const from = total === 0 ? 0 : (safePage - 1) * pageSize + 1
  const to = Math.min(total, safePage * pageSize)
  const pages = buildPages(safePage, totalPages)

  return (
    <nav
      aria-label={label}
      style={{
        display: 'flex',
        flexWrap: 'wrap',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 12,
        paddingTop: 12,
        borderTop: '1px solid var(--border)',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
        <span style={muted}>
          {total === 0 ? `0 ${itemLabel}` : `Mostrando ${from}–${to} de ${total} ${itemLabel}`}
        </span>
        {onPageSizeChange && (
          <label style={{ ...muted, display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12.5 }}>
            Por página
            <select
              aria-label={`Itens por página (${label})`}
              value={pageSize}
              onChange={(e) => onPageSizeChange(Number(e.target.value))}
              style={{ ...input, minHeight: 32, padding: '0 8px', fontSize: 12.5 }}
            >
              {pageSizeOptions.map((n) => (
                <option key={n} value={n}>{n}</option>
              ))}
            </select>
          </label>
        )}
      </div>

      {totalPages > 1 && (
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          <button
            type="button"
            style={pageBtn()}
            disabled={safePage <= 1}
            onClick={() => onPageChange(safePage - 1)}
          >
            Anterior
          </button>
          {pages.map((p, i) =>
            p === '…' ? (
              <span key={`gap-${i}`} style={{ ...muted, padding: '0 4px' }} aria-hidden="true">…</span>
            ) : (
              <button
                key={p}
                type="button"
                aria-current={p === safePage ? 'page' : undefined}
                style={pageBtn(p === safePage)}
                onClick={() => onPageChange(p)}
              >
                {p}
              </button>
            ),
          )}
          <button
            type="button"
            style={pageBtn()}
            disabled={safePage >= totalPages}
            onClick={() => onPageChange(safePage + 1)}
          >
            Próxima
          </button>
        </div>
      )}
    </nav>
  )
}
