import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { get } from '../../api/client'
import { ErrorLine, btn, h2, muted, panel } from './shared'

export function ResumePreview({ cardKey }: { cardKey: string }) {
  const q = useQuery({ queryKey: ['card', cardKey, 'resume'], queryFn: () => get<{ markdown: string }>(`/api/cards/${cardKey}/resume`) })
  const [copied, setCopied] = useState(false)
  const md = q.data?.markdown ?? ''
  const approxTokens = md ? Math.max(1, Math.ceil(md.length / 4)) : 0

  const copy = async () => {
    if (!md) return
    try {
      await navigator.clipboard?.writeText(md)
      setCopied(true)
      setTimeout(() => setCopied(false), 1800)
    } catch {
      // ignora se clipboard não estiver disponível
    }
  }

  return (
    <section id="pacote" aria-labelledby="pac-t" style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <h2 id="pac-t" style={h2}>Pacote de retomada (prévia)</h2>
          {approxTokens > 0 && <span className="badge mono">~{approxTokens.toLocaleString('pt-BR')} tokens</span>}
        </div>
        {md && (
          <button type="button" style={{ ...btn, minHeight: 30, padding: '0 10px', fontSize: 12 }} onClick={copy}>
            {copied ? 'Copiado!' : 'Copiar pacote'}
          </button>
        )}
      </div>
      {q.isLoading && <p style={{ ...muted, margin: 0 }}>Gerando…</p>}
      <ErrorLine error={q.error} />
      {md && (
        <pre
          className="mono scroll-list"
          style={{
            margin: 0, whiteSpace: 'pre-wrap', fontSize: 12.5, lineHeight: 1.5,
            padding: 12, borderRadius: 8, background: '#0F1116', border: '1px solid #1C2029',
            maxHeight: 420, overflowY: 'auto',
          }}
        >
          {md}
        </pre>
      )}
    </section>
  )
}
