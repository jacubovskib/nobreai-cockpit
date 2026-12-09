import { useEffect, useId, useRef, type ReactNode } from 'react'

// Diálogo modal: fecha com Esc e clique fora, foca o primeiro campo (ou botão)
// ao abrir e devolve o foco a quem o abriu ao fechar.
export function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const id = useId()
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null
    ref.current?.querySelector<HTMLElement>('input, select, textarea, button')?.focus()
    return () => opener?.focus()
  }, [])

  // No document: o foco cai no body quando o botão focado fica desabilitado.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <div className="dialog-backdrop" role="presentation" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div ref={ref} className="dialog" role="dialog" aria-modal="true" aria-labelledby={id}>
        <h2 id={id} style={{ margin: 0, fontSize: 16 }}>{title}</h2>
        {children}
      </div>
    </div>
  )
}
