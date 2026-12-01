import { useMemo, useRef, useState } from 'react'
import { useCards, useMemories, usePrompts } from '../../api/queries'
import type { Card, Memory, Project, Prompt } from '../../api/types'
import { cardPiece, memoryPiece, promptsFor } from './inputModel'
import { inputFor, useInputReady, type TileInputHandle } from './inputRegistry'
import { MAX_COLUMN, columnCards, columnMemories } from './panelModel'

export interface PanelColumnProps {
  terminalId: string; agent: string; project: Project | null; cardKey: string
  ended: boolean // terminal encerrado: não há barra para receber
}

type Tab = 'prompts' | 'memorias' | 'cards'
const TABS: { id: Tab; label: string }[] = [
  { id: 'prompts', label: 'Prompts' }, { id: 'memorias', label: 'Memórias' }, { id: 'cards', label: 'Cards' },
]
const NO_PROMPTS: Prompt[] = []
const NO_CARDS: Card[] = []
const NO_MEMS: Memory[] = []

interface Item { key: string; label: string; hint: string; pick(h: TileInputHandle): void }

const muted: React.CSSProperties = { margin: 0, color: 'var(--text-2)', fontSize: 13 }

export function PanelColumn({ terminalId, agent, project, cardKey, ended }: PanelColumnProps) {
  const [tab, setTab] = useState<Tab>('prompts')
  // Uma busca por aba: trocar de aba não herda o filtro da outra.
  const [queries, setQueries] = useState<Record<Tab, string>>({ prompts: '', memorias: '', cards: '' })
  const promptsQ = usePrompts()
  const cardsQ = useCards()
  const memsQ = useMemories(project?.id ?? null, true)
  const ready = useInputReady(terminalId)
  const prompts = Array.isArray(promptsQ.data) ? promptsQ.data : NO_PROMPTS
  const cards = Array.isArray(cardsQ.data) ? cardsQ.data : NO_CARDS
  const mems = Array.isArray(memsQ.data) ? memsQ.data : NO_MEMS
  const q = queries[tab].trim()
  const pending = tab === 'prompts' ? promptsQ.isPending : tab === 'memorias' ? memsQ.isPending : cardsQ.isPending
  const tabRefs = useRef<Record<Tab, HTMLButtonElement | null>>({ prompts: null, memorias: null, cards: null })
  const ids = (t: Tab) => ({ tab: `${terminalId}-tab-${t}`, panel: `${terminalId}-panel` })

  // Setas trocam de aba e levam o foco (roving tabIndex).
  const onTabKey = (e: React.KeyboardEvent) => {
    const d = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
    if (d === 0) return
    e.preventDefault()
    const next = TABS[(TABS.findIndex((t) => t.id === tab) + d + TABS.length) % TABS.length].id
    setTab(next)
    tabRefs.current[next]?.focus()
  }

  const all = useMemo<Item[]>(() => {
    if (tab === 'prompts') {
      return promptsFor(prompts, agent, project, q).map((p) => ({ key: 'p' + p.id, label: p.name, hint: '#' + p.slug, pick: (h) => h.pickPrompt(p.slug) }))
    }
    if (tab === 'memorias') {
      return columnMemories(mems, project, q).map((m) => ({ key: 'm' + m.id, label: memoryPiece(m), hint: '', pick: (h) => h.insert(memoryPiece(m)) }))
    }
    return columnCards(cards, cardKey, q).map((c) => ({ key: 'c' + c.id, label: `${c.key} · ${c.title}`, hint: '', pick: (h) => h.insert(cardPiece(c)) }))
  }, [tab, prompts, mems, cards, agent, project, cardKey, q])

  const shown = all.slice(0, MAX_COLUMN)
  const usable = ready && !ended

  return (
    <aside aria-label="Peças" style={{ display: 'flex', flexDirection: 'column', gap: 8, minHeight: 0, minWidth: 0, padding: 8 }}>
      <input
        aria-label="Buscar peças"
        placeholder="Buscar"
        value={queries[tab]}
        onChange={(e) => setQueries({ ...queries, [tab]: e.target.value })}
        style={{ font: 'inherit', padding: '6px 8px', borderRadius: 8, border: '1px solid #3A404D', background: 'transparent', color: 'inherit' }}
      />
      <div role="tablist" aria-label="Tipo de peça" onKeyDown={onTabKey} style={{ display: 'flex', gap: 4 }}>
        {TABS.map((t) => (
          <button
            key={t.id}
            ref={(el) => { tabRefs.current[t.id] = el }}
            id={ids(t.id).tab}
            type="button"
            role="tab"
            aria-selected={tab === t.id}
            aria-controls={ids(t.id).panel}
            tabIndex={tab === t.id ? 0 : -1}
            onClick={() => setTab(t.id)}
            style={{
              flex: 1, font: 'inherit', fontSize: 13, padding: '4px 6px', borderRadius: 6, border: '1px solid #3A3F4B', cursor: 'pointer',
              background: tab === t.id ? '#2A2F3A' : 'transparent', color: 'inherit',
            }}
          >{t.label}</button>
        ))}
      </div>
      {!usable && <p style={muted}>{ended ? 'Terminal encerrado.' : 'Libere a entrada para inserir.'}</p>}
      <div role="tabpanel" id={ids(tab).panel} aria-labelledby={ids(tab).tab} style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 2 }}>
        {shown.length === 0 && <p style={muted}>{pending ? 'Carregando…' : 'Nada encontrado.'}</p>}
        {shown.map((it) => (
          <button
            key={it.key}
            type="button"
            disabled={!usable}
            title={it.label}
            onClick={() => { const h = inputFor(terminalId); if (h) it.pick(h) }}
            style={{
              font: 'inherit', fontSize: 13, textAlign: 'left', padding: '6px 8px', borderRadius: 8, border: 0, background: 'transparent',
              cursor: usable ? 'pointer' : 'default', color: usable ? 'inherit' : 'var(--text-2)',
              display: 'flex', gap: 8, justifyContent: 'space-between', overflow: 'hidden',
            }}
          >
            <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{it.label}</span>
            {it.hint && <span style={{ color: 'var(--text-2)' }}>{it.hint}</span>}
          </button>
        ))}
        {all.length > MAX_COLUMN && <p style={muted}>Refine a busca para ver mais.</p>}
      </div>
    </aside>
  )
}
