import type { CSSProperties } from 'react'
import type { Action, Me } from './types'

export const CUSTO_RESTRITO = 'custo visível só ao dono e ao admin'
export const pode = (me: Me | undefined, a: Action) => !!me?.can?.includes(a)

// Estilos compartilhados das telas do time (mesmos tokens do Cockpit local).
export const panel: CSSProperties = {
  background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 10, padding: 16,
  display: 'flex', flexDirection: 'column', gap: 10,
}
export const input: CSSProperties = {
  background: 'var(--bg)', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 8,
  padding: '8px 10px', font: 'inherit', width: '100%',
}
export const btn: CSSProperties = {
  background: 'var(--nav-active)', color: '#fff', border: '1px solid var(--border)', borderRadius: 8,
  padding: '0 14px', minHeight: 36, font: 'inherit', cursor: 'pointer',
}
export const btnPrimary: CSSProperties = { ...btn, background: '#2a4a82', borderColor: '#3b63a8' }
export const label: CSSProperties = { fontSize: 12, color: 'var(--text-2)', fontWeight: 500 }

export function ErrorLine({ text }: { text: string }) {
  return text ? <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>{text}</p> : null
}

// Aviso até a sincronização (plano 2): os cards ainda não chegam ao Cockpit do dev.
export function SyncNotice() {
  return (
    <p role="note" style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>
      O Cockpit do dev ainda não recebe os cards: a sincronização chega na próxima etapa.
    </p>
  )
}

export const when = (iso: string) => new Date(iso).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' })

// Texto das ações que só chegam com a descida (plano 2b); o servidor responde 409 com o mesmo texto.
export const SOON_2B = 'disponível quando a descida chegar (plano 2b)'

// Dinheiro no formato pt-BR: "US$ 1,23".
export const usd = (v: number) => `US$ ${v.toFixed(2).replace('.', ',')}`

// Duração curta: "45s", "10min", "1h02min".
export function duration(sec: number) {
  if (sec < 60) return `${Math.max(0, Math.round(sec))}s`
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min}min`
  return `${Math.floor(min / 60)}h${String(min % 60).padStart(2, '0')}min`
}

// Destino depois do login: só caminhos do próprio site. Quem decide é o
// parser de URL do navegador (ele ignora tab e quebra de linha, trata \ como
// / e resolve . e ..), não uma conferência de prefixo.
export function voltaPara(params: URLSearchParams) {
  const v = params.get('volta') ?? ''
  if (v === '') return '/'
  try {
    const u = new URL(v, location.origin)
    if (u.origin !== location.origin) return '/'
    // "/.//evil.com" resolve para o pathname "//evil.com": o resultado também
    // tem de ser um caminho do próprio site quando lido de novo.
    const out = u.pathname + u.search + u.hash
    return !out.startsWith('//') && new URL(out, location.origin).origin === location.origin ? out : '/'
  } catch {
    return '/'
  }
}
