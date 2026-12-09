import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { ApiError, del, post } from '../../api/client'
import { useRefreshCards } from '../../api/queries'
import type { CardSummary } from '../../api/types'
import { Dialog } from '../../ui/Dialog'
import { ErrorLine, btn, btnPrimary, muted } from './shared'

type Props = {
  card: Pick<CardSummary, 'key' | 'title' | 'type' | 'children'>
  onClose: () => void
  onDone: () => void
}

const text: React.CSSProperties = { margin: 0 }
const actions: React.CSSProperties = { display: 'flex', flexWrap: 'wrap', justifyContent: 'flex-end', gap: 8 }
const path = (key: string) => `/api/cards/${encodeURIComponent(key)}`

export function ArchiveDialog({ card, onClose, onDone }: Props) {
  const refresh = useRefreshCards()
  const archive = useMutation({
    mutationFn: () => post(`${path(card.key)}/archive`),
    onSuccess: () => { onDone(); return refresh() },
  })
  const kids = card.type === 'epico' ? card.children?.total ?? 0 : 0
  return (
    <Dialog title={`Arquivar ${card.key}`} onClose={() => { if (!archive.isPending) onClose() }}>
      <p style={{ ...text, ...muted }}>{card.key} · {card.title}</p>
      <p style={text}>O card sai do board; histórico e custo ficam. Dá para restaurar.</p>
      {kids > 0 && <p style={text}>{kids === 1 ? 'A filha vai junto.' : `As ${kids} filhas vão junto.`}</p>}
      <ErrorLine error={archive.error} />
      <div style={actions}>
        <button type="button" style={btn} disabled={archive.isPending} onClick={onClose}>Cancelar</button>
        <button type="button" style={btnPrimary} disabled={archive.isPending} onClick={() => archive.mutate()}>Arquivar</button>
      </div>
    </Dialog>
  )
}

// A recusa da exclusão não tem código: o servidor diz "arquive-o" quando
// arquivar resolve (histórico de agente e filhas), e não no terminal aberto.
const archiveHelps = (e: unknown) => e instanceof ApiError && e.status === 409 && /arquive-o/i.test(e.message)

export function DeleteDialog({ card, onClose, onDone }: Props) {
  const refresh = useRefreshCards()
  const [archiving, setArchiving] = useState(false)
  const remove = useMutation({
    mutationFn: () => del(path(card.key)),
    // onDone antes de reler: a página do card sai antes de pedir o card excluído.
    onSuccess: () => { onDone(); return refresh() },
  })
  // Arquivar passa pela própria confirmação (o épico avisa das filhas) e só fecha:
  // onDone quer dizer "excluído".
  if (archiving) return <ArchiveDialog card={card} onClose={onClose} onDone={onClose} />
  return (
    <Dialog title={`Excluir ${card.key}`} onClose={() => { if (!remove.isPending) onClose() }}>
      <p style={{ ...text, ...muted }}>{card.key} · {card.title}</p>
      <p style={text}>Não dá para desfazer.</p>
      <ErrorLine error={remove.error} />
      <div style={actions}>
        <button type="button" style={btn} disabled={remove.isPending} onClick={onClose}>Cancelar</button>
        {archiveHelps(remove.error) && <button type="button" style={btn} onClick={() => setArchiving(true)}>Arquivar em vez disso</button>}
        <button type="button" style={{ ...btn, borderColor: 'var(--err)', color: 'var(--err)' }} disabled={remove.isPending} onClick={() => remove.mutate()}>
          Excluir de vez
        </button>
      </div>
    </Dialog>
  )
}
