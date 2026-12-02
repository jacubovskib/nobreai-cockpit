import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { useQuery } from '@tanstack/react-query'
import { get } from '../../api/client'
import type { FsDirs } from '../../api/types'
import { ErrorLine, btn, btnPrimary, input, muted } from '../card/shared'

const part: CSSProperties = { ...btn, minHeight: 32, padding: '0 8px', border: 0 }
const badge: CSSProperties = { marginLeft: 6 }

// Partes clicáveis do caminho: cada uma leva ao seu prefixo.
function crumbs(path: string): { label: string; path: string }[] {
  const names = path.split('/').filter(Boolean)
  return [{ label: '/', path: '/' }, ...names.map((n, i) => ({ label: n, path: '/' + names.slice(0, i + 1).join('/') }))]
}

// Seletor de pastas: só nomes de subpastas, dentro da home (o daemon recusa o resto).
// listMaxHeight: num diálogo, a lista rola sozinha e os botões ficam à vista.
// autoFocus: foca "Colar caminho" ao abrir.
export function FolderPicker({ start, onUse, onCancel, listMaxHeight, autoFocus }: {
  start?: string; onUse: (path: string) => void; onCancel: () => void; listMaxHeight?: string; autoFocus?: boolean
}) {
  const [path, setPath] = useState(start ?? '')
  const [paste, setPaste] = useState('')
  const q = useQuery({
    queryKey: ['fs-dirs', path],
    queryFn: () => get<FsDirs>(path === '' ? '/api/fs/dirs' : `/api/fs/dirs?path=${encodeURIComponent(path)}`),
    retry: false,
  })
  // Um caminho que falha (colado ou clicado) não apaga a última pasta boa.
  const [good, setGood] = useState<FsDirs | null>(null)
  useEffect(() => { if (q.data) setGood(q.data) }, [q.data])
  const data = q.data ?? good
  const here = data?.path
  const go = () => { if (paste.trim() !== '') setPath(paste.trim()) }
  // Navegar troca a lista e desmonta o botão clicado: o foco cairia no body.
  // Vai para a primeira subpasta ou, sem nenhuma, para "Usar esta pasta".
  const root = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = root.current
    if (!el || !here || (document.activeElement && document.activeElement !== document.body)) return
    el.querySelector<HTMLElement>('ul button, [data-use]')?.focus()
  }, [here])
  return (
    <div ref={root} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <nav aria-label="Caminho da pasta" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 2 }}>
        {here && crumbs(here).map((c, i) => (
          <span key={c.path} style={{ display: 'inline-flex', alignItems: 'center' }}>
            {i > 1 && <span style={muted} aria-hidden="true">/</span>}
            <button type="button" style={part} onClick={() => setPath(c.path)}>{c.label}</button>
          </span>
        ))}
      </nav>
      {/* Sem <form>: o seletor também vive dentro de outro formulário (Novo
          terminal), e Enter aqui não pode enviar o de fora. */}
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <label style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)', flex: 1, minWidth: 240 }}>Colar caminho
          <input style={{ ...input, fontFamily: 'var(--mono)' }} placeholder="/home/você/workspace/projeto" value={paste} onChange={(e) => setPaste(e.target.value)} autoFocus={autoFocus}
            onKeyDown={(e) => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); go() } }} />
        </label>
        <button type="button" style={{ ...btn, alignSelf: 'flex-end' }} disabled={paste.trim() === ''} onClick={go}>Ir</button>
      </div>
      {q.isPending && !data && <p style={muted}>Lendo a pasta…</p>}
      <ErrorLine error={q.error} />
      {data && data.dirs.length === 0 && <p style={muted}>Nenhuma subpasta.</p>}
      {data && data.dirs.length > 0 && (
        <ul aria-label="Subpastas" style={{ listStyle: 'none', margin: 0, padding: 0, display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: 4, ...(listMaxHeight ? { maxHeight: listMaxHeight, overflowY: 'auto' } : {}) }}>
          {data.parent !== '' && <li><button type="button" style={{ ...btn, width: '100%' }} onClick={() => setPath(data.parent)}>.. (pasta acima)</button></li>}
          {data.dirs.map((d) => (
            <li key={d.path}>
              <button type="button" style={{ ...btn, width: '100%', justifyContent: 'flex-start' }} onClick={() => setPath(d.path)}>
                {d.name}/
                {d.git && <span className="badge" style={badge}>git</span>}
                {d.registered && <span className="badge" style={badge}>cadastrado</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <button type="button" data-use style={btnPrimary} disabled={!here} onClick={() => here && onUse(here)}>Usar esta pasta</button>
        <button type="button" style={btn} onClick={onCancel}>Cancelar</button>
      </div>
    </div>
  )
}
