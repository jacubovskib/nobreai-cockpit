import { useState } from 'react'
import { Link, Navigate, NavLink, Outlet, Route, Routes, useNavigate, useSearchParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { teamFetch } from './api'
import { useMe } from './queries'
import { Admin } from './pages/Admin'
import { AcceptInvite } from './pages/AcceptInvite'
import { Backlog } from './pages/Backlog'
import { Board } from './pages/Board'
import { CardPage } from './pages/CardPage'
import { Device } from './pages/Device'
import { Login } from './pages/Login'
import { NewCard } from './pages/NewCard'
import { ResetPassword } from './pages/ResetPassword'
import { btn, pode, voltaPara } from './ui'

function Shell() {
  const me = useMe()
  const nav = useNavigate()
  const qc = useQueryClient()
  const [logoutError, setLogoutError] = useState('')
  async function logout() {
    setLogoutError('')
    try {
      const res = await teamFetch('/api/logout', { method: 'POST', noRedirect: true })
      if (!res.ok) throw new Error('logout')
    } catch {
      setLogoutError('Não foi possível sair; tente de novo.')
      return
    }
    qc.clear()
    nav('/login')
  }
  if (me.isPending) return <p style={{ padding: 24, color: 'var(--text-2)' }}>Carregando…</p>
  if (me.isError) return <p role="alert" style={{ padding: 24, color: 'var(--err)' }}>Não foi possível entrar. <Link to="/login">Ir para o login</Link></p>
  const link = ({ isActive }: { isActive: boolean }) => ({ color: isActive ? '#fff' : 'var(--nav-text)', textDecoration: 'none', fontWeight: isActive ? 600 : 400 })
  return (
    <>
      <header style={{ display: 'flex', flexWrap: 'wrap', gap: 18, alignItems: 'center', padding: '12px 32px', borderBottom: '1px solid var(--border)', background: 'var(--sidebar)' }}>
        <strong style={{ marginRight: 8 }}>NobreAI Cockpit · time</strong>
        <NavLink to="/" end style={link}>Board</NavLink>
        <NavLink to="/backlog" style={link}>Backlog</NavLink>
        {(pode(me.data, 'editar_backlog') || pode(me.data, 'editar_epico')) && <NavLink to="/novo" style={link}>Nova história</NavLink>}
        {(me.data.role === 'admin' || pode(me.data, 'configurar_time')) && <NavLink to="/time" style={link}>Time</NavLink>}
        <span style={{ marginLeft: 'auto', color: 'var(--text-2)' }}>{me.data.name}</span>
        <button type="button" style={btn} onClick={logout}>Sair</button>
        {logoutError && <span role="alert" style={{ color: 'var(--err)', fontSize: 13 }}>{logoutError}</span>}
      </header>
      <main className="main"><Outlet /></main>
    </>
  )
}

// Quem já está logado e abre /login vai para o board.
function LoginRoute() {
  const me = useMe(true)
  const [params] = useSearchParams()
  if (me.data) return <Navigate to={voltaPara(params)} replace />
  return <Login />
}

const Soon = ({ text }: { text: string }) => <p className="placeholder">{text}</p>

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginRoute />} />
      <Route path="/convite/:token" element={<AcceptInvite />} />
      <Route path="/redefinir/:token" element={<ResetPassword />} />
      <Route element={<Shell />}>
        <Route path="/" element={<Board />} />
        <Route path="/backlog" element={<Backlog />} />
        <Route path="/card/:key" element={<CardPage />} />
        <Route path="/dispositivo" element={<Device />} />
        <Route path="/novo" element={<NewCard />} />
        <Route path="/time" element={<Admin />} />
        <Route path="*" element={<Soon text="Página não encontrada." />} />
      </Route>
    </Routes>
  )
}
