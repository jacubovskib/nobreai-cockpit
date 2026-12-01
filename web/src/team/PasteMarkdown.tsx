import { useState } from 'react'
import { errText, teamApi } from './api'
import { LIMITS } from './types'
import { ErrorLine, btn, btnPrimary, input, label } from './ui'

export interface Parsed { title: string; goal: string; done_when: string }

// Área para colar o markdown do assistente; "Preencher" chama o servidor e devolve os três campos.
// disabled trava abrir e preencher (ex.: enquanto os campos colados antes ainda estão salvando).
export function PasteMarkdown({ onParsed, action = 'Preencher', disabled = false }: { onParsed: (p: Parsed) => void; action?: string; disabled?: boolean }) {
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function fill() {
    setBusy(true)
    setError('')
    try {
      const p = await teamApi<Parsed>('/api/markdown/parse', { method: 'POST', body: { text } })
      onParsed(p)
      setOpen(false)
      setText('')
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  if (!open) return <button type="button" style={{ ...btn, alignSelf: 'flex-start' }} disabled={disabled} onClick={() => setOpen(true)}>Colar markdown</button>
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <label style={label} htmlFor="md-colado">Markdown colado</label>
      <textarea id="md-colado" style={{ ...input, minHeight: 140, fontFamily: 'var(--mono)' }} maxLength={LIMITS.long * 3}
        value={text} onChange={(e) => setText(e.target.value)} />
      <div style={{ display: 'flex', gap: 8 }}>
        <button type="button" style={btnPrimary} disabled={disabled || busy || text.trim() === ''} onClick={fill}>{action}</button>
        <button type="button" style={btn} onClick={() => { setOpen(false); setError('') }}>Fechar</button>
      </div>
      <ErrorLine text={error} />
    </div>
  )
}
