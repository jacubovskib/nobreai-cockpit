import type { CSSProperties } from 'react'

// Estilos compartilhados entre o Board e o "+ Criar".
export const selectStyle: CSSProperties = {
  minHeight: 36, padding: '0 8px', background: 'var(--surface)', color: 'var(--text)',
  border: '1px solid #2E333E', borderRadius: 8, font: 'inherit', fontSize: 12.5,
}
export const action: CSSProperties = {
  display: 'inline-flex', alignItems: 'center', justifyContent: 'center', minHeight: 30, padding: '0 10px',
  borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)',
  fontSize: 12, fontWeight: 500, textDecoration: 'none',
}
export const actionPrimary: CSSProperties = { ...action, border: '1px solid #E8EAEE', background: '#E8EAEE', color: '#0E1014' }
export const smallBtn: CSSProperties = {
  minHeight: 28, padding: '0 8px', borderRadius: 6, border: '1px solid #2E333E',
  background: 'var(--surface)', color: 'var(--text)', font: 'inherit', fontSize: 12, cursor: 'pointer',
}
