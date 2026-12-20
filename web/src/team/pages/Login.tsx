import { useEffect, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, errText, teamApi } from '../api'
import { Button, ErrorLine, voltaPara } from '../ui'
import { AuthCard, AuthField, AuthFrame } from './AuthFrame'

export function Login() {
  const nav = useNavigate()
  const [params] = useSearchParams()
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  // Servidor sem admin: só um 200 pedido por esta tela leva ao /setup (o do cache pode ser de antes do
  // setup); 404, erro, lentidão ou ?entrar (o "Já tenho conta" do /setup) deixam o formulário normal.
  const setup = useQuery({
    queryKey: ['setup-status'],
    queryFn: () => teamApi<{ open: boolean }>('/api/setup/status', { noRedirect: true }),
    retry: false,
  })
  const irAoSetup = setup.isSuccess && setup.isFetchedAfterMount && !params.has('entrar')
  useEffect(() => { if (irAoSetup) nav('/setup', { replace: true }) }, [irAoSetup, nav])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await teamApi('/api/login', { method: 'POST', body: { email, password }, noRedirect: true })
      await qc.invalidateQueries({ queryKey: ['me'] })
      nav(voltaPara(params))
    } catch (err) {
      setError(err instanceof ApiError && err.status === 401 ? 'e-mail ou senha incorretos' : errText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthFrame>
      <AuthCard title="Entrar" lead="Acesse o espaço do seu time." onSubmit={submit}>
        <AuthField id="email" label="E-mail" type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
        <AuthField id="senha" label="Senha" type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        <ErrorLine text={error} />
        <Button type="submit" variant="primary" className="team-auth-submit" disabled={busy}>Entrar</Button>
      </AuthCard>
    </AuthFrame>
  )
}
