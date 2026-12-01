import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { ErrorLine, btnPrimary, input, label, panel } from '../ui'

// Página do link de `nobre-team reset-password`: define a senha nova e já entra.
export function ResetPassword() {
  const { token = '' } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const info = useQuery({
    queryKey: ['reset', token],
    queryFn: () => teamApi<{ email: string; name: string }>(`/api/resets/${encodeURIComponent(token)}`, { noRedirect: true }),
    retry: false,
  })
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await teamApi(`/api/resets/${encodeURIComponent(token)}`, { method: 'POST', body: { password }, noRedirect: true })
      qc.clear() // a sessão é outra: nada do cache antigo vale
      nav('/')
    } catch (err) {
      setError(errText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <main style={{ maxWidth: 380, margin: '12vh auto', padding: 16 }}>
      <form onSubmit={submit} style={panel}>
        <h1 style={{ fontSize: 20 }}>Redefinir senha</h1>
        {info.isPending && <p style={{ margin: 0, color: 'var(--text-2)' }}>Carregando…</p>}
        {info.isError && <ErrorLine text={errText(info.error)} />}
        {info.data && (
          <>
            <p style={{ margin: 0, color: 'var(--text-2)' }}>Nova senha para <strong style={{ color: 'var(--text)' }}>{info.data.email}</strong></p>
            <label style={label} htmlFor="nova-senha">Nova senha</label>
            <input id="nova-senha" type="password" autoComplete="new-password" required style={input} value={password} onChange={(e) => setPassword(e.target.value)} />
            <p style={{ margin: 0, color: 'var(--text-2)', fontSize: 12.5 }}>As outras sessões abertas com a senha antiga são encerradas.</p>
            <ErrorLine text={error} />
            <button type="submit" style={btnPrimary} disabled={busy}>Redefinir senha</button>
          </>
        )}
      </form>
    </main>
  )
}
