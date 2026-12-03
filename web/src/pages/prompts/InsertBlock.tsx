import { useEffect, useRef, useState } from 'react'
import { useKnowledgeBlocks } from '../../api/knowledge'
import { btn, input, muted, srOnly } from '../card/shared'
import { canPack } from '../knowledge/BlockItem'
import { blockLabel } from '../terminals/inputModel'

// InsertBlock: o botão "Inserir bloco" e a busca nos blocos Verificados. Enter
// escolhe o destacado, setas movem e Esc fecha; quem usa devolve o foco ao
// editor (onPick e onClose).
export function InsertBlock({ project, global, onPick, onClose }: {
  project: number | null
  global: boolean // o prompt vale para todos os projetos
  onPick(id: number): void
  onClose(): void
}) {
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const [active, setActive] = useState(0)
  const ref = useRef<HTMLInputElement>(null)
  const found = useKnowledgeBlocks(q.trim(), project)
  const list = (Array.isArray(found.data) ? found.data : []).filter(canPack)
  const mark = Math.min(active, Math.max(list.length - 1, 0))
  useEffect(() => { if (open) ref.current?.focus() }, [open])

  const close = () => { setOpen(false); setQ(''); setActive(0); onClose() }
  const pick = (id: number) => { setOpen(false); setQ(''); setActive(0); onPick(id) }
  const onKey = (e: React.KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close() }
    else if (list.length === 0) return
    else if (e.key === 'ArrowDown') { e.preventDefault(); setActive((mark + 1) % list.length) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setActive((mark - 1 + list.length) % list.length) }
    else if (e.key === 'Enter') { e.preventDefault(); pick(list[mark].id) }
  }

  if (!open) {
    return <button type="button" style={btn} onClick={() => setOpen(true)}>Inserir bloco</button>
  }
  return (
    <div role="group" aria-label="Inserir bloco" onKeyDown={onKey} style={{ display: 'flex', flexDirection: 'column', gap: 6, padding: 10, border: '1px solid var(--border)', borderRadius: 8, background: 'var(--bg)' }}>
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, ...muted }}>
        <span style={srOnly}>Buscar bloco Verificado</span>
        <input ref={ref} type="search" style={input} placeholder="Buscar bloco Verificado" value={q} onChange={(e) => { setQ(e.target.value); setActive(0) }} />
      </label>
      {global && <p style={{ ...muted, margin: 0 }}>Este prompt vale para todos os projetos: um bloco de projeto só aparece nos cards daquele projeto.</p>}
      {q.trim() !== '' && list.length === 0 && !found.isPending && <p style={{ ...muted, margin: 0 }}>Nenhum bloco Verificado encontrado.</p>}
      <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 2 }}>
        {list.map((b, i) => (
          <li key={b.id}>
            <button
              type="button"
              aria-current={i === mark ? 'true' : undefined}
              onClick={() => pick(b.id)}
              onMouseMove={() => setActive(i)}
              style={{ ...btn, width: '100%', justifyContent: 'flex-start', border: 0, background: i === mark ? '#2A2F3A' : 'transparent', textAlign: 'left' }}
            >
              {blockLabel(b)}
            </button>
          </li>
        ))}
      </ul>
      <div><button type="button" style={btn} onClick={close}>Cancelar</button></div>
    </div>
  )
}
