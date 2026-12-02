import { useState } from 'react'
import { errText, teamApi } from './api'
import { LIMITS } from './types'
import { ErrorLine, btn, btnPrimary, input, label } from './ui'

export interface Parsed {
  title: string; goal: string; done_when: string
  criteria?: string[]; points?: number | null; type?: string; epic?: string
}

export const ASSISTENTES = ['Claude', 'ChatGPT', 'Gemini', 'Copilot', 'outro']
const ASSISTENTE_KEY = 'nobre-team:assistente'
function lerAssistente() {
  try {
    const v = localStorage.getItem(ASSISTENTE_KEY) ?? ''
    return ASSISTENTES.includes(v) ? v : ''
  } catch {
    return ''
  }
}
function guardarAssistente(v: string) {
  try { localStorage.setItem(ASSISTENTE_KEY, v) } catch { /* sem armazenamento: só não lembra */ }
}

// Área para colar o markdown do assistente; "Preencher" chama o servidor e devolve os campos lidos.
// onParsed recebe também o assistente escolhido ("" = não dizer).
// disabled trava abrir e preencher (ex.: enquanto os campos colados antes ainda estão salvando).
export function PasteMarkdown({ onParsed, action = 'Preencher', disabled = false }: { onParsed: (p: Parsed, via: string) => void; action?: string; disabled?: boolean }) {
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [via, setVia] = useState(lerAssistente)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function fill() {
    setBusy(true)
    setError('')
    try {
      const p = await teamApi<Parsed>('/api/markdown/parse', { method: 'POST', body: { text } })
      onParsed(p, via)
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
      <label style={label} htmlFor="md-assistente">De qual assistente?</label>
      <select id="md-assistente" style={input} value={via} onChange={(e) => { setVia(e.target.value); guardarAssistente(e.target.value) }}>
        {ASSISTENTES.map((a) => <option key={a} value={a}>{a}</option>)}
        <option value="">não dizer</option>
      </select>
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
