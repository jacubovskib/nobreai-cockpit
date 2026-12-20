import { useState } from 'react'
import { errText, teamApi } from './api'
import { LIMITS } from './types'
import { Button, ErrorLine } from './ui'
import './styles/paste.css'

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
// inline: já vem aberta, sem o botão de abrir nem o de fechar (aba da Nova história).
export function PasteMarkdown({ onParsed, action = 'Preencher', disabled = false, inline = false }: {
  onParsed: (p: Parsed, via: string) => void; action?: string; disabled?: boolean; inline?: boolean
}) {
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
      // Limpa antes de avisar: quem recebe pode trocar de aba e desmontar este componente.
      setOpen(false)
      setText('')
      onParsed(p, via)
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  if (!inline && !open) return <Button className="team-paste-open" disabled={disabled} onClick={() => setOpen(true)}>Colar markdown</Button>
  return (
    <div className="team-paste">
      <div className="team-paste-field">
        <label className="team-field-label" htmlFor="md-assistente">De qual assistente?</label>
        <select id="md-assistente" className="team-input team-paste-select" value={via} onChange={(e) => { setVia(e.target.value); guardarAssistente(e.target.value) }}>
          {ASSISTENTES.map((a) => <option key={a} value={a}>{a}</option>)}
          <option value="">não dizer</option>
        </select>
      </div>
      <div className="team-paste-field">
        <label className="team-field-label" htmlFor="md-colado">Markdown colado</label>
        <textarea id="md-colado" className="team-input team-paste-text" maxLength={LIMITS.long * 3}
          value={text} onChange={(e) => setText(e.target.value)} />
      </div>
      <div className="team-paste-actions">
        <Button variant="primary" disabled={disabled || busy || text.trim() === ''} onClick={fill}>{action}</Button>
        {!inline && <Button onClick={() => { setOpen(false); setError('') }}>Fechar</Button>}
      </div>
      <ErrorLine text={error} />
    </div>
  )
}
