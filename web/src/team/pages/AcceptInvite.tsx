import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { ErrorLine, btnPrimary, input, label, panel } from '../ui'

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
    <main style={{ maxWidth: 380, margin: '12vh auto', padding: 16 }}>
      <form onSubmit={submit} style={panel}>
        <h1 style={{ fontSize: 20 }}>Criar sua conta</h1>
        {invite.isPending && <p style={{ margin: 0, color: 'var(--text-2)' }}>Carregando…</p>}
        {invite.isError && <ErrorLine text={errText(invite.error)} />}
        {invite.data && (
          <>
            <p style={{ margin: 0, color: 'var(--text-2)' }}>Convite para <strong style={{ color: 'var(--text)' }}>{invite.data.email}</strong></p>
            <label style={label} htmlFor="nome">Nome</label>
            <input id="nome" required style={input} value={name} onChange={(e) => setName(e.target.value)} />
            <label style={label} htmlFor="senha">Senha</label>
            <input id="senha" type="password" autoComplete="new-password" required style={input} value={password} onChange={(e) => setPassword(e.target.value)} />
            <ErrorLine text={error} />
            <button type="submit" style={btnPrimary} disabled={busy}>Criar conta</button>
          </>
        )}
      </form>
    </main>
  )
}
