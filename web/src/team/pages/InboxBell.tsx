import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { IconBell } from '../icons'
import { useInbox, useMarkAllInboxRead, useMarkInboxRead, useMarkTriageSeen, useTriages } from '../queries'
import { ago } from '../signal'
import { INBOX_TEXT, type CardTriage } from '../types'
import { Button } from '../ui'

// Triagens que terminaram (com resumo ou erro) e produto ainda não viu.
export const triagensNaoVistas = (list: CardTriage[] | undefined) =>
  (list ?? []).filter((t) => (t.status === 'done' || t.status === 'error') && !t.seen_by_product_at)

// Caixa de entrada do topo: avisos não lidos e retornos de triagem ainda não
// vistos, num popover. A contagem soma os dois, para um erro de agente não
// ficar escondido atrás do popover fechado.
export function InboxBell() {
  const inbox = useInbox()
  const triages = useTriages()
  const markRead = useMarkInboxRead()
  const markAll = useMarkAllInboxRead()
  const markSeen = useMarkTriageSeen()
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const btnRef = useRef<HTMLButtonElement>(null)
  const unread = inbox.data?.unread ?? 0
  const items = inbox.data?.items ?? []
  const retornos = triagensNaoVistas(triages.data)
  const total = unread + retornos.length

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { setOpen(false); btnRef.current?.focus() }
    }
    const onDown = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('mousedown', onDown)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('mousedown', onDown)
    }
  }, [open])

  const label = total === 0 ? 'Sem avisos novos' : total === 1 ? '1 aviso não lido' : `${total} avisos não lidos`
  const now = new Date()
  return (
    <div ref={root} className="team-bell">
      <button ref={btnRef} type="button" className={`team-icon-btn${total > 0 ? ' has-alert' : ''}`} aria-label={label} aria-expanded={open}
        aria-haspopup="dialog" onClick={() => setOpen((o) => !o)}>
        <IconBell size={15} />
        {total > 0 && <span aria-hidden="true" className="team-bell-count">{total}</span>}
      </button>
      {open && (
        <div role="dialog" aria-label="Avisos" className="team-bell-panel">
          {items.length === 0 && retornos.length === 0 ? <p className="team-bell-empty">Nada novo</p> : (
            <>
              {retornos.length > 0 && (
                <>
                  <span className="team-eyebrow">Retorno dos agentes</span>
                  <ul className="team-bell-list">
                    {retornos.map((t) => (
                      <li key={t.id} className={`team-bell-item ${t.status === 'done' ? 'done' : 'error'}`}>
                        <strong>
                          {t.status === 'done'
                            ? `Resumo do agente de ${t.assignee_name} para ${t.card_key} (${t.card_title})`
                            : `Erro no agente de ${t.assignee_name} para ${t.card_key}`}
                        </strong>
                        {t.summary && <span className="team-bell-text">{t.summary}</span>}
                        {t.error && <span className="team-bell-error">{t.error}</span>}
                        <div className="team-bell-acts">
                          <Link to={`/historia/${encodeURIComponent(t.card_key)}`} onClick={() => setOpen(false)}>Abrir história</Link>
                          <Button size="xs" onClick={() => markSeen.mutate(t.id)}>Dispensar</Button>
                        </div>
                      </li>
                    ))}
                  </ul>
                </>
              )}
              {items.length > 0 && (
                <>
                  <div className="team-bell-head">
                    <span className="team-eyebrow">Avisos</span>
                    {unread > 0 && <Button size="xs" variant="ghost" onClick={() => markAll.mutate()}>Marcar todas como lidas</Button>}
                  </div>
                  <ul className="team-bell-list">
                    {items.map((i) => (
                      <li key={i.id} className={`team-bell-item${i.read_at ? '' : ' unread'}`}>
                        <strong>{i.read_at ? '' : <span className="team-sr-only">Não lido: </span>}{INBOX_TEXT[i.kind] ?? i.kind}</strong>
                        <span>{i.title}</span>
                        <div className="team-bell-acts">
                          <Link to={`/card/${encodeURIComponent(i.card_key)}`} onClick={() => setOpen(false)}>{i.card_key}</Link>
                          <span className="team-bell-when">{ago(i.created_at, now)}</span>
                          {!i.read_at && <Button size="xs" onClick={() => markRead.mutate(i.id)}>Marcar como lida</Button>}
                        </div>
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </>
          )}
        </div>
      )}
    </div>
  )
}
