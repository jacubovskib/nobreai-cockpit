import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, errText, teamApi } from '../api'
import { Button, ErrorLine, buttonClass } from '../ui'
import { AuthCard, AuthField, AuthFrame } from './AuthFrame'

// Configuração inicial: cria o primeiro administrador com o token de boot do log do servidor.
export function Setup() {
  const nav = useNavigate()
  const qc = useQueryClient()
  // 404 = já concluído; qualquer outra falha (rede, etc.) deixa o formulário aparecer.
  const status = useQuery({
    queryKey: ['setup-status'],
    queryFn: () => teamApi<{ open: boolean }>('/api/setup/status', { noRedirect: true }),
    retry: false,
  })
  const [token, setToken] = useState('')
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await teamApi('/api/setup', { method: 'POST', body: { token, name, email, password }, noRedirect: true })
      await qc.invalidateQueries({ queryKey: ['me'] })
      nav('/')
    } catch (err) {
      setError(errText(err))
    } finally {
      setBusy(false)
    }
  }

  const concluido = status.error instanceof ApiError && status.error.status === 404

  return (
    <AuthFrame>
      {status.isPending ? (
        <p className="team-auth-loading">Carregando…</p>
      ) : concluido ? (
        <AuthCard title="Configuração inicial já concluída" lead="Este servidor já tem um administrador.">
          <Link to="/login" className={buttonClass('primary', 'md', 'team-auth-submit')}>Ir para o login</Link>
        </AuthCard>
      ) : (
        <AuthCard title="Configuração inicial" lead="Crie o primeiro administrador com o token de boot que o servidor mostrou no log." onSubmit={submit}>
          <AuthField id="token" label="Token de boot" required autoComplete="off" value={token} onChange={(e) => setToken(e.target.value)} />
          <AuthField id="nome" label="Nome" required value={name} onChange={(e) => setName(e.target.value)} />
          <AuthField id="email" label="E-mail" type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
          <AuthField id="senha" label="Senha" type="password" autoComplete="new-password" required minLength={10} hint="Mínimo de 10 caracteres."
            value={password} onChange={(e) => setPassword(e.target.value)} />
          <ErrorLine text={error} />
          <Button type="submit" variant="primary" className="team-auth-submit" disabled={busy}>Criar administrador</Button>
          <Link to="/login?entrar=1" className="team-auth-alt">Já tenho conta</Link>
        </AuthCard>
      )}
    </AuthFrame>
  )
}
