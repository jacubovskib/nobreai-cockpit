import type { CSSProperties } from 'react'

// Estilos compartilhados das telas do time (mesmos tokens do Cockpit local).
export const panel: CSSProperties = {
  background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 10, padding: 16,
  display: 'flex', flexDirection: 'column', gap: 10,
}
export const input: CSSProperties = {
  background: 'var(--bg)', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 8,
  padding: '8px 10px', font: 'inherit', width: '100%',
}
export const btn: CSSProperties = {
  background: 'var(--nav-active)', color: '#fff', border: '1px solid var(--border)', borderRadius: 8,
  padding: '0 14px', minHeight: 36, font: 'inherit', cursor: 'pointer',
}
export const btnPrimary: CSSProperties = { ...btn, background: '#2a4a82', borderColor: '#3b63a8' }
export const label: CSSProperties = { fontSize: 12, color: 'var(--text-2)', fontWeight: 500 }

export function ErrorLine({ text }: { text: string }) {
  return text ? <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>{text}</p> : null
}

// Aviso até a sincronização (plano 2): os cards ainda não chegam ao Cockpit do dev.
export function SyncNotice() {
  return (
    <p role="note" style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>
      O Cockpit do dev ainda não recebe os cards: a sincronização chega na próxima etapa.
    </p>
  )
}

export const when = (iso: string) => new Date(iso).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' })
