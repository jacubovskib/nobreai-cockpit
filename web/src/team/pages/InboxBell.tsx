import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useInbox, useMarkAllInboxRead, useMarkInboxRead } from '../queries'
import { ago } from '../signal'
import { INBOX_TEXT } from '../types'
import { btn } from '../ui'

// Sino da caixa de entrada: contagem de não lidas e painel com a lista.
export function InboxBell() {
  const inbox = useInbox()
  const markRead = useMarkInboxRead()
  const markAll = useMarkAllInboxRead()
  const [open, setOpen] = useState(false)
  const btnRef = useRef<HTMLButtonElement>(null)
  const unread = inbox.data?.unread ?? 0
  const items = inbox.data?.items ?? []

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { setOpen(false); btnRef.current?.focus() }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open])

  const label = unread === 0 ? 'Sem avisos novos' : unread === 1 ? '1 aviso não lido' : `${unread} avisos não lidos`
  const now = new Date()
  return (
    <div className="team-bell">
      <button ref={btnRef} type="button" style={btn} className="team-bell-btn" aria-label={label} aria-expanded={open} aria-haspopup="dialog" onClick={() => setOpen((o) => !o)}>
        <span aria-hidden="true">🔔</span>
        {unread > 0 && <span aria-hidden="true" className="team-bell-count">{unread}</span>}
      </button>
      {open && (
        <div role="dialog" aria-label="Avisos" className="team-bell-panel">
          {items.length === 0 ? <p style={{ margin: 0, color: 'var(--text-2)' }}>Nada novo</p> : (
            <>
              {unread > 0 && <button type="button" style={btn} onClick={() => markAll.mutate()}>Marcar todas como lidas</button>}
              <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
                {items.map((i) => (
                  <li key={i.id} className={`team-bell-item${i.read_at ? '' : ' unread'}`}>
                    <strong>{i.read_at ? '' : <span className="sr-only">Não lido: </span>}{INBOX_TEXT[i.kind] ?? i.kind}</strong>
                    <span>{i.title}</span>
                    <Link to={`/card/${encodeURIComponent(i.card_key)}`} onClick={() => setOpen(false)}>{i.card_key}</Link>
                    <span className="team-bell-when">{ago(i.created_at, now)}</span>
                    {!i.read_at && <button type="button" style={btn} onClick={() => markRead.mutate(i.id)}>Marcar como lida</button>}
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}
    </div>
  )
}
