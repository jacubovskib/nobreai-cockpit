import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { Button, ErrorLine } from '../ui'
import { AuthCard, AuthField, AuthFrame } from './AuthFrame'

export function AcceptInvite() {
  const { token = '' } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const invite = useQuery({
    queryKey: ['invite', token],
    queryFn: () => teamApi<{ email: string; role: string }>(`/api/invites/${encodeURIComponent(token)}`, { noRedirect: true }),
    retry: false,
  })
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await teamApi(`/api/invites/${encodeURIComponent(token)}/accept`, { method: 'POST', body: { name, password }, noRedirect: true })
      await qc.invalidateQueries({ queryKey: ['me'] })
      nav('/')
    } catch (err) {
      setError(errText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthFrame>
      <AuthCard title="Criar sua conta" onSubmit={submit}>
        {invite.isPending && <p className="team-auth-loading">Carregando…</p>}
        {invite.isError && <ErrorLine text={errText(invite.error)} />}
        {invite.data && (
          <>
            <p className="team-auth-text">Convite para <strong>{invite.data.email}</strong></p>
            <AuthField id="nome" label="Nome" required value={name} onChange={(e) => setName(e.target.value)} />
            <AuthField id="senha" label="Senha" type="password" autoComplete="new-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
            <ErrorLine text={error} />
            <Button type="submit" variant="primary" className="team-auth-submit" disabled={busy}>Criar conta</Button>
          </>
        )}
      </AuthCard>
    </AuthFrame>
  )
}
