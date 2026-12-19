import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { Button, ErrorLine } from '../ui'
import { AuthCard, AuthField, AuthFrame } from './AuthFrame'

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
    <AuthFrame>
      <AuthCard title="Redefinir senha" onSubmit={submit}>
        {info.isPending && <p className="team-auth-loading">Carregando…</p>}
        {info.isError && <ErrorLine text={errText(info.error)} />}
        {info.data && (
          <>
            <p className="team-auth-text">Nova senha para <strong>{info.data.email}</strong></p>
            <AuthField id="nova-senha" label="Nova senha" type="password" autoComplete="new-password" required
              hint="As outras sessões abertas com a senha antiga são encerradas." value={password} onChange={(e) => setPassword(e.target.value)} />
            <ErrorLine text={error} />
            <Button type="submit" variant="primary" className="team-auth-submit" disabled={busy}>Redefinir senha</Button>
          </>
        )}
      </AuthCard>
    </AuthFrame>
  )
}
