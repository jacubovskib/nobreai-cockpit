import { useState } from 'react'
import { Link, Navigate, NavLink, Outlet, Route, Routes, useNavigate, useSearchParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { teamFetch } from './api'
import { useMarkTriageSeen, useMe, useSettings, useSprintBoard, useTeamStatus, useTriages } from './queries'
import { Admin } from './pages/Admin'
import { AcceptInvite } from './pages/AcceptInvite'
import { Backlog } from './pages/Backlog'
import { Board } from './pages/Board'
import { CardPage } from './pages/CardPage'
import { InboxBell } from './pages/InboxBell'
import { Device } from './pages/Device'
import { Login } from './pages/Login'
import { NewCard } from './pages/NewCard'
import { ProductChat } from './pages/ProductChat'
import { ResetPassword } from './pages/ResetPassword'
import { Setup } from './pages/Setup'
import { Sprint } from './pages/Sprint'
import { Story } from './pages/Story'
import { btn, pode, voltaPara } from './ui'

const secao = { margin: '0 8px 4px', fontSize: 11, textTransform: 'uppercase' as const, letterSpacing: '0.06em', color: 'var(--text-2)' }

function Shell() {
  const me = useMe()
  const settings = useSettings()
  const ts = useTeamStatus()
  const triages = useTriages()
  const markSeen = useMarkTriageSeen()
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
  const link = ({ isActive }: { isActive: boolean }) => (isActive ? 'active' : undefined)
  const unreadTriages = (triages.data ?? []).filter((t) => (t.status === 'done' || t.status === 'error') && !t.seen_by_product_at)
  return (
    <div className="team-shell">
      <aside className="team-sidebar">
        <div className="team-brand">
          <strong>NobreAI Cockpit</strong>
          <span className="team-sub">time · servidor do time</span>
          {settings.data && <span className="team-name">{settings.data.name}</span>}
          <InboxBell />
        </div>
        <nav className="team-nav" aria-label="Principal">
          <div className="team-section">
            <span style={secao}>Produto</span>
            <NavLink to="/sprint" className={link}>Sprint ativo</NavLink>
            <NavLink to="/backlog" className={link}>Backlog</NavLink>
            <NavLink to="/chat" className={link}>
              Assistente{unreadTriages.length > 0 ? ` (${unreadTriages.length})` : ''}
            </NavLink>
            {(pode(me.data, 'editar_backlog') || pode(me.data, 'editar_epico')) && <NavLink to="/novo" className={link}>Nova história</NavLink>}
          </div>
          <div className="team-section">
            <span style={secao}>Engenharia</span>
            <NavLink to="/agentes" className={link}>Board dos agentes</NavLink>
          </div>
        </nav>
        <div className="team-foot">
          {(me.data.role === 'admin' || pode(me.data, 'configurar_time')) && <NavLink to="/time" className={link}>Time</NavLink>}
          <span className="team-me">{me.data.name}</span>
          <button type="button" style={btn} onClick={logout}>Sair</button>
          {logoutError && <span role="alert" style={{ color: 'var(--err)', fontSize: 13 }}>{logoutError}</span>}
          <span className="team-conn" style={{ color: ts.isSuccess ? 'var(--text)' : 'var(--text-2)' }}>
            <span aria-hidden="true" className="team-dot" style={{ background: ts.isSuccess ? 'var(--ok)' : '#6b7280' }} />
            {ts.isSuccess ? 'servidor do time conectado' : ts.isPending ? 'conectando ao servidor do time…' : 'sem conexão com o servidor do time'}
          </span>
          {ts.isSuccess && <span className="team-count">{ts.data.members} membros · {ts.data.devices_synced} nobred sincronizados</span>}
        </div>
      </aside>
      <main className="main team-content">
        {unreadTriages.length > 0 && (
          <div role="status" style={{ marginBottom: 16, display: 'flex', flexDirection: 'column', gap: 8 }}>
            {unreadTriages.map((t) => (
              <div
                key={t.id}
                style={{
                  padding: '12px 14px',
                  borderRadius: 10,
                  border: t.status === 'done' ? '1px solid var(--ok)' : '1px solid var(--err)',
                  background: 'var(--surface)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 6,
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                  <strong>
                    {t.status === 'done'
                      ? `Resumo do agente de ${t.assignee_name} para ${t.card_key} (${t.card_title})`
                      : `Erro no agente de ${t.assignee_name} para ${t.card_key}`}
                  </strong>
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                    <Link to={`/historia/${t.card_key}`} style={{ fontSize: 13 }}>Abrir história</Link>
                    <button type="button" style={btn} onClick={() => markSeen.mutate(t.id)}>Dispensar</button>
                  </div>
                </div>
                {t.summary && <div style={{ whiteSpace: 'pre-wrap', fontSize: 13, lineHeight: 1.45 }}>{t.summary}</div>}
                {t.error && <div style={{ fontSize: 13, color: 'var(--err)' }}>{t.error}</div>}
              </div>
            ))}
          </div>
        )}
        <Outlet />
      </main>
    </div>
  )
}

// Quem já está logado e abre /login vai para o board.
function LoginRoute() {
  const me = useMe(true)
  const [params] = useSearchParams()
  if (me.data) return <Navigate to={voltaPara(params)} replace />
  return <Login />
}

// A página inicial vai para o Sprint ativo; sem sprint ativo, para o board dos agentes.
function Home() {
  const sb = useSprintBoard()
  if (sb.isPending) return <p style={{ padding: 24, color: 'var(--text-2)' }}>Carregando…</p>
  return <Navigate to={sb.data?.board ? '/sprint' : '/agentes'} replace />
}

const Soon = ({ text }: { text: string }) => <p className="placeholder">{text}</p>

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginRoute />} />
      <Route path="/setup" element={<Setup />} />
      <Route path="/convite/:token" element={<AcceptInvite />} />
      <Route path="/redefinir/:token" element={<ResetPassword />} />
      <Route element={<Shell />}>
        <Route path="/" element={<Home />} />
        <Route path="/agentes" element={<Board />} />
        <Route path="/sprint" element={<Sprint />} />
        <Route path="/backlog" element={<Backlog />} />
        <Route path="/chat" element={<ProductChat />} />
        <Route path="/card/:key" element={<CardPage />} />
        <Route path="/historia/:key" element={<Story />} />
        <Route path="/dispositivo" element={<Device />} />
        <Route path="/novo" element={<NewCard />} />
        <Route path="/time" element={<Admin />} />
        <Route path="*" element={<Soon text="Página não encontrada." />} />
      </Route>
    </Routes>
  )
}
