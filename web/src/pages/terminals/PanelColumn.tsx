import { useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError, post } from '../../api/client'
import { useCards, useMemories, usePrompts } from '../../api/queries'
import type { Card, Memory, Project, Prompt } from '../../api/types'
import { AGENT_IDS, slugify } from '../prompts/PromptDrawer'
import { cardPiece, memoryPiece, promptsFor } from './inputModel'
import { inputFor, useInputReady, type TileInputHandle } from './inputRegistry'
import { MAX_COLUMN, columnCards, columnMemories } from './panelModel'

export interface PanelColumnProps {
  terminalId: string; agent: string; project: Project | null; cardKey: string
  ended: boolean // terminal encerrado: não há barra para receber
  autoFocusSearch?: boolean
  onCollapse?: () => void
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
const miniBtn: React.CSSProperties = {
  font: 'inherit', fontSize: 12, padding: '3px 8px', borderRadius: 6,
  border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', cursor: 'pointer',
}

export function PanelColumn({ terminalId, agent, project, cardKey, ended, autoFocusSearch, onCollapse }: PanelColumnProps) {
  const qc = useQueryClient()
  const [tab, setTab] = useState<Tab>('prompts')
  // Uma busca por aba: trocar de aba não herda o filtro da outra.
  const [queries, setQueries] = useState<Record<Tab, string>>({ prompts: '', memorias: '', cards: '' })
  const [savingOpen, setSavingOpen] = useState(false)
  const [saveName, setSaveName] = useState('')
  const [saveBody, setSaveBody] = useState('')
  const [saveBusy, setSaveBusy] = useState(false)
  const [saveErr, setSaveErr] = useState('')
  const [saveOk, setSaveOk] = useState('')

  const promptsQ = usePrompts()
  const cardsQ = useCards()
  const memsQ = useMemories(project?.id ?? null, true)
  const ready = useInputReady(terminalId)
  const prompts = Array.isArray(promptsQ.data) ? promptsQ.data : NO_PROMPTS
  const cards = Array.isArray(cardsQ.data) ? cardsQ.data : NO_CARDS
  const mems = Array.isArray(memsQ.data) ? memsQ.data : NO_MEMS
  const q = queries[tab].trim()
  const pending = tab === 'prompts' ? promptsQ.isPending : tab === 'memorias' ? memsQ.isPending : cardsQ.isPending
  const searchRef = useRef<HTMLInputElement>(null)
  const tabRefs = useRef<Record<Tab, HTMLButtonElement | null>>({ prompts: null, memorias: null, cards: null })
  const ids = (t: Tab) => ({ tab: `${terminalId}-tab-${t}`, panel: `${terminalId}-panel` })

  useEffect(() => {
    if (autoFocusSearch) searchRef.current?.focus()
  }, [autoFocusSearch])

  useEffect(() => {
    if (!saveOk) return
    const timer = setTimeout(() => setSaveOk(''), 3000)
    return () => clearTimeout(timer)
  }, [saveOk])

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

  const openSaveForm = () => {
    const currentText = inputFor(terminalId)?.getText?.() ?? ''
    setSaveName('')
    setSaveBody(currentText)
    setSaveErr('')
    setSaveOk('')
    setSavingOpen(true)
  }

  const submitPrompt = async () => {
    const name = saveName.trim()
    const body = saveBody.trim()
    if (!name) { setSaveErr('Informe um nome.'); return }
    if (!body) { setSaveErr('Informe o texto do prompt.'); return }
    setSaveBusy(true)
    setSaveErr('')
    const baseSlug = slugify(name)
    const create = (s: string) => post<{ slug: string }>('/api/prompts', {
      name,
      slug: s,
      tag: '',
      description: '',
      body,
      agents: [...AGENT_IDS],
      project_id: project ? project.id : null,
      is_default_handoff: false,
    })
    try {
      let created: { slug: string }
      try {
        created = await create(baseSlug)
      } catch (e) {
        if (e instanceof ApiError && e.status === 409) {
          const suffix = '-' + String(Date.now()).slice(-4)
          created = await create((baseSlug.slice(0, 40 - suffix.length).replace(/-+$/, '') || 'prompt') + suffix)
        } else {
          throw e
        }
      }
      qc.invalidateQueries({ queryKey: ['prompts'] })
      setSavingOpen(false)
      setSaveOk(`Salvo (#${created.slug})`)
    } catch (e) {
      setSaveErr(e instanceof ApiError && e.message ? e.message : 'Não foi possível salvar.')
    } finally {
      setSaveBusy(false)
    }
  }

  return (
    <aside aria-label="Peças" style={{ display: 'flex', flexDirection: 'column', gap: 8, minHeight: 0, minWidth: 0, padding: 8 }}>
      {onCollapse && (
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
          <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text-2)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
            Buscar &amp; Peças
          </span>
          <button type="button" aria-label="Recolher painel de busca" style={miniBtn} onClick={onCollapse}>
            Recolher ›
          </button>
        </div>
      )}
      <div style={{ position: 'relative', display: 'flex', alignItems: 'center' }}>
        <input
          ref={searchRef}
          aria-label="Buscar peças"
          placeholder="Buscar"
          value={queries[tab]}
          onChange={(e) => setQueries({ ...queries, [tab]: e.target.value })}
          onKeyDown={(e) => {
            if (e.key === 'Escape' && queries[tab] !== '') {
              e.preventDefault()
              e.stopPropagation()
              setQueries({ ...queries, [tab]: '' })
            }
          }}
          style={{ flex: 1, minWidth: 0, font: 'inherit', padding: '6px 26px 6px 8px', borderRadius: 8, border: '1px solid #3A404D', background: 'transparent', color: 'inherit' }}
        />
        {queries[tab] !== '' && (
          <button
            type="button"
            aria-label="Limpar busca"
            onClick={() => { setQueries({ ...queries, [tab]: '' }); searchRef.current?.focus() }}
            style={{ position: 'absolute', right: 6, border: 0, background: 'transparent', color: 'var(--text-2)', cursor: 'pointer', font: 'inherit', padding: '0 4px' }}
          >
            ×
          </button>
        )}
      </div>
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

      {tab === 'prompts' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
            <button
              type="button"
              style={{ ...miniBtn, color: 'var(--ok)', borderColor: '#24502C' }}
              onClick={() => (savingOpen ? setSavingOpen(false) : openSaveForm())}
            >
              {savingOpen ? 'Cancelar' : '+ Salvar prompt'}
            </button>
            {saveOk && <span role="status" style={{ fontSize: 12, color: 'var(--ok)' }}>{saveOk}</span>}
          </div>
          {savingOpen && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, padding: 8, borderRadius: 8, border: '1px solid #3A3F4B', background: '#11141B' }}>
              <input
                aria-label="Nome do novo prompt"
                placeholder="Nome do prompt"
                value={saveName}
                onChange={(e) => { setSaveName(e.target.value); setSaveErr('') }}
                style={{ font: 'inherit', fontSize: 12.5, padding: '5px 8px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'var(--bg)', color: 'inherit' }}
              />
              <textarea
                aria-label="Corpo do novo prompt"
                placeholder="Texto do prompt…"
                rows={3}
                value={saveBody}
                onChange={(e) => { setSaveBody(e.target.value); setSaveErr('') }}
                style={{ font: 'inherit', fontSize: 12.5, padding: '5px 8px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'var(--bg)', color: 'inherit', resize: 'vertical' }}
              />
              {saveErr && <span role="alert" style={{ fontSize: 12, color: 'var(--err)' }}>{saveErr}</span>}
              <button
                type="button"
                disabled={saveBusy}
                onClick={() => void submitPrompt()}
                style={{ ...miniBtn, background: 'var(--accent, #3987E5)', borderColor: 'transparent', color: '#fff', fontWeight: 600 }}
              >
                {saveBusy ? 'Salvando…' : 'Salvar prompt'}
              </button>
            </div>
          )}
        </div>
      )}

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
