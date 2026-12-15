import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, errText, teamApi } from '../api'
import { ErrorLine, btnPrimary, input, label, panel } from '../ui'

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
    <main style={{ maxWidth: 380, margin: '12vh auto', padding: 16 }}>
      {status.isPending ? (
        <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
      ) : concluido ? (
        <div style={panel}>
          <h1 style={{ fontSize: 20 }}>Configuração inicial já concluída</h1>
          <Link to="/login">Ir para o login</Link>
        </div>
      ) : (
        <form onSubmit={submit} style={panel}>
          <h1 style={{ fontSize: 20 }}>Configuração inicial</h1>
          <p style={{ margin: 0, color: 'var(--text-2)' }}>Crie o primeiro administrador com o token de boot que o servidor mostrou no log.</p>
          <label style={label} htmlFor="token">Token de boot</label>
          <input id="token" required autoComplete="off" style={input} value={token} onChange={(e) => setToken(e.target.value)} />
          <label style={label} htmlFor="nome">Nome</label>
          <input id="nome" required style={input} value={name} onChange={(e) => setName(e.target.value)} />
          <label style={label} htmlFor="email">E-mail</label>
          <input id="email" type="email" autoComplete="username" required style={input} value={email} onChange={(e) => setEmail(e.target.value)} />
          <label style={label} htmlFor="senha">Senha</label>
          <input id="senha" type="password" autoComplete="new-password" required minLength={10} style={input} value={password} onChange={(e) => setPassword(e.target.value)} />
          <span style={{ color: 'var(--text-2)', fontSize: 12 }}>Mínimo de 10 caracteres.</span>
          <ErrorLine text={error} />
          <button type="submit" style={btnPrimary} disabled={busy}>Criar administrador</button>
          <Link to="/login?entrar=1">Já tenho conta</Link>
        </form>
      )}
    </main>
  )
}
