import { useState, type CSSProperties } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { hhmm, knowledgeOff, pagesText, useKnowledgeStatus, type KnowledgeStatus } from '../../api/knowledge'
import { btn, errText, muted } from '../card/shared'

const box: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 10, border: '1px solid var(--border)', fontSize: 13 }
const LOGIN_CMD = 'nobre conhecimento login'

// connectedText: "Confluence · pela API · atualizado às 10:42 · 1.234 páginas".
function connectedText(st: KnowledgeStatus): string {
  const parts = ['Confluence', 'pela API']
  const sw = st.last_sweep
  if (sw?.status === 'rodando') parts.push('atualizando agora')
  else if (sw?.finished_at) parts.push(`atualizado às ${hhmm(sw.finished_at)}`)
  parts.push(pagesText(st.pages))
  return parts.join(' · ')
}

// O token nunca é digitado na web: o login é pelo terminal, e a faixa dá o
// comando para copiar.
function LoginBand({ refused }: { refused: boolean }) {
  const [copied, setCopied] = useState<'ok' | 'fail' | null>(null)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(LOGIN_CMD)
      setCopied('ok')
    } catch {
      setCopied('fail')
    }
  }
  return (
    <>
      <strong style={{ color: 'var(--warn)', fontWeight: 500 }}>Confluence: precisa de login</strong>
      {refused && <span style={muted}>O Confluence recusou o token guardado.</span>}
      <span style={muted}>No terminal:</span>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
        <code className="mono">{LOGIN_CMD}</code>
        <button type="button" style={{ ...btn, minHeight: 32 }} onClick={copy}>{copied === 'ok' ? 'Copiado' : 'Copiar'}</button>
      </div>
      {copied === 'fail' && <span role="status" style={{ ...muted, color: 'var(--warn)' }}>Não foi possível copiar; digite o comando no terminal.</span>}
    </>
  )
}

// O pé do trilho: o estado da fonte, a faixa de login ou o aviso de que o
// daemon não tem o Second Brain.
export function SourceFooter() {
  const qc = useQueryClient()
  const status = useKnowledgeStatus()
  const again = (
    <div>
      <button type="button" style={{ ...btn, minHeight: 32 }} disabled={status.isFetching}
        onClick={() => qc.invalidateQueries({ queryKey: ['knowledge', 'status'] })}>Verificar de novo</button>
    </div>
  )
  if (status.isPending) return <div style={box} aria-live="polite"><span style={muted}>verificando a fonte…</span></div>
  if (status.isError) {
    if (knowledgeOff(status.error)) {
      return <div role="status" style={box}><span style={muted}>O Second Brain não está disponível neste daemon.</span></div>
    }
    return (
      <div role="status" style={box}>
        <span style={{ color: 'var(--warn)' }}>Confluence: {errText(status.error)}</span>
        {again}
      </div>
    )
  }
  const st = status.data
  const c = st.connection
  if (c.state === 'sem_credencial' || c.state === 'token_recusado') {
    return <div role="status" style={box}><LoginBand refused={c.state === 'token_recusado'} />{again}</div>
  }
  if (c.state === 'sem_conexao') {
    return (
      <div role="status" style={box}>
        <span style={{ color: 'var(--warn)' }}>{c.since ? `Confluence: sem conexão desde ${hhmm(c.since)}` : 'Confluence: sem conexão'}</span>
      </div>
    )
  }
  return <div role="status" style={box}><span style={muted}>{connectedText(st)}</span></div>
}
