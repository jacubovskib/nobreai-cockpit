import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { teamApi } from '../api'
import { IconAgents, IconAssistant, IconBacklog, IconPlus, IconPulse, IconSearch, IconSprint, IconTeam } from '../icons'
import type { Card, Me } from '../types'
import { Modal, podeCriarItem, podeVerTime } from '../ui'

interface Entrada { id: string; icon: ReactNode; label: string; meta: string; to: string }

const MAX_CARDS = 20

// Rotas que a pessoa pode abrir; as mesmas da barra lateral e do topo.
function rotas(me: Me | undefined): Entrada[] {
  const out: Entrada[] = [
    { id: 'r-pulse', icon: <IconPulse />, label: 'Pulse do time', meta: 'Produto', to: '/pulse' },
    { id: 'r-sprint', icon: <IconSprint />, label: 'Sprint ativo', meta: 'Produto', to: '/sprint' },
    { id: 'r-backlog', icon: <IconBacklog />, label: 'Backlog', meta: 'Produto', to: '/backlog' },
    { id: 'r-chat', icon: <IconAssistant />, label: 'Assistente', meta: 'Produto', to: '/chat' },
    { id: 'r-agentes', icon: <IconAgents />, label: 'Board dos agentes', meta: 'Engenharia', to: '/agentes' },
  ]
  if (podeVerTime(me)) out.push({ id: 'r-time', icon: <IconTeam />, label: 'Time', meta: 'Gestão', to: '/time' })
  if (podeCriarItem(me)) out.push({ id: 'r-novo', icon: <IconPlus />, label: 'Nova história', meta: 'Ação', to: '/novo' })
  return out
}

// Paleta de comandos (⌘K / Ctrl+K): rotas e cards do time filtrados por chave
// ou título. Só é montada aberta, então os cards são buscados só nessa hora.
export function CommandPalette({ me, onClose }: { me: Me | undefined; onClose: () => void }) {
  const nav = useNavigate()
  const listId = useId()
  const list = useRef<HTMLUListElement>(null)
  const [q, setQ] = useState('')
  const [idx, setIdx] = useState(0)
  // Mesma chave do Board dos agentes sem filtro: os dois dividem o cache.
  const cards = useQuery({ queryKey: ['cards', ''], queryFn: () => teamApi<Card[]>('/api/cards') })

  const termo = q.trim().toLowerCase()
  const bate = (...textos: string[]) => !termo || textos.some((t) => t.toLowerCase().includes(termo))
  const entradas: Entrada[] = [
    ...rotas(me).filter((r) => bate(r.label)),
    ...(cards.data ?? []).filter((c) => bate(c.key, c.title.value)).slice(0, MAX_CARDS).map((c) => ({
      id: `c-${c.key}`, icon: <span className="team-mono team-cmdk-key">{c.key}</span>, label: c.title.value,
      meta: c.is_item ? 'História' : 'Card', to: `/${c.is_item ? 'historia' : 'card'}/${encodeURIComponent(c.key)}`,
    })),
  ]
  const ativo = Math.min(idx, entradas.length - 1)

  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' })
  }, [ativo])

  function abrir(e: Entrada | undefined) {
    if (!e) return
    onClose()
    nav(e.to)
  }
  function onKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown') { e.preventDefault(); setIdx(entradas.length ? (ativo + 1) % entradas.length : 0) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setIdx(entradas.length ? (ativo - 1 + entradas.length) % entradas.length : 0) }
    else if (e.key === 'Enter') { e.preventDefault(); abrir(entradas[ativo]) }
  }

  const optId = (e: Entrada) => `${listId}-${e.id}`
  return (
    <Modal label="Busca rápida" onClose={onClose} top className="team-cmdk">
      <div className="team-cmdk-input-wrap">
        <IconSearch />
        <input data-autofocus className="team-cmdk-input" role="combobox" aria-label="Buscar tela ou card" aria-expanded="true" aria-controls={listId}
          aria-autocomplete="list" aria-activedescendant={entradas[ativo] ? optId(entradas[ativo]) : undefined}
          placeholder="Ir para tela, história ou card…" autoComplete="off" value={q}
          onChange={(e) => { setQ(e.target.value); setIdx(0) }} onKeyDown={onKey} />
        <span className="team-kbd" aria-hidden="true">Esc</span>
      </div>
      <ul ref={list} id={listId} role="listbox" aria-label="Resultados" className="team-cmdk-list">
        {entradas.map((e, i) => (
          // O foco fica no campo; o clique escolhe a opção (mouseDown não tira o foco).
          <li key={e.id} id={optId(e)} role="option" aria-selected={i === ativo} className="team-cmdk-item"
            onMouseDown={(ev) => ev.preventDefault()} onMouseEnter={() => setIdx(i)} onClick={() => abrir(e)}>
            <span className="team-cmdk-icon">{e.icon}</span>
            <span className="team-grow team-truncate">{e.label}</span>
            <span className="team-cmdk-meta">{e.meta}</span>
          </li>
        ))}
      </ul>
      {cards.isError && <p role="status" className="team-cmdk-note">Não foi possível carregar os cards.</p>}
      {entradas.length === 0 && !cards.isError && (
        <p role="status" className="team-cmdk-note">{cards.isPending ? 'Carregando cards…' : 'Nenhum resultado encontrado'}</p>
      )}
    </Modal>
  )
}
