import { useEffect, useState } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { teamFetch } from '../api'
import { IconAgents, IconAssistant, IconBacklog, IconCheck, IconLogout, IconMenu, IconMoon, IconPlus, IconPulse, IconSearch, IconSprint, IconSun, IconTeam } from '../icons'
import { gatesQuery } from '../pages/Decisions'
import { InboxBell, triagensNaoVistas } from '../pages/InboxBell'
import { useMe, useSettings, useTeamStatus, useTriages } from '../queries'
import { Avatar, Button, buttonClass, podeCriarItem, podeVerTime } from '../ui'
import { useTheme } from '../useTheme'
import { CommandPalette } from './CommandPalette'

const MAC = typeof navigator !== 'undefined' && /mac|iphone|ipad/i.test(navigator.platform)
const navClass = ({ isActive }: { isActive: boolean }) => `team-nav-item${isActive ? ' active' : ''}`

// Casca das telas logadas: barra lateral (gaveta abaixo de 760 px), barra de topo e conteúdo.
export function Shell() {
  const me = useMe()
  const settings = useSettings()
  const ts = useTeamStatus()
  const triages = useTriages()
  const { theme, toggle } = useTheme()
  const nav = useNavigate()
  const loc = useLocation()
  const qc = useQueryClient()
  const [logoutError, setLogoutError] = useState('')
  const [menu, setMenu] = useState(false)
  const [palette, setPalette] = useState(false)

  // Trocar de tela fecha a gaveta.
  useEffect(() => setMenu(false), [loc.pathname])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPalette((p) => !p)
      } else if (e.key === 'Escape') setMenu(false)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])

  // Decisões do orquestrador que esperam um papel que esta pessoa tem.
  const gates = useQuery(gatesQuery)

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

  if (me.isPending) return <p className="team-loading">Carregando…</p>
  if (me.isError) return <p role="alert" className="team-fatal">Não foi possível entrar. <Link to="/login">Ir para o login</Link></p>
  const naoVistas = triagensNaoVistas(triages.data).length
  const meusPapeis = me.data?.approval_roles ?? []
  const aDecidir = (gates.data ?? []).filter((g) => g.missing.some((r) => meusPapeis.includes(r))).length
  const atalho = MAC ? '⌘K' : 'Ctrl K'
  return (
    <div className="team-shell">
      <button type="button" tabIndex={-1} aria-hidden="true" className={`team-drawer-backdrop${menu ? ' open' : ''}`} onClick={() => setMenu(false)} />
      <aside id="team-sidebar" className={`team-sidebar${menu ? ' open' : ''}`}>
        <div className="team-brand">
          <span aria-hidden="true" className="team-brand-mark">NT</span>
          <div className="team-brand-info">
            <strong className="team-brand-title">Nobre Teams</strong>
            <span className="team-sub">time · servidor do time</span>
          </div>
        </div>
        {settings.data && <span className="team-name" title="Nome do time">{settings.data.name}</span>}
        <nav className="team-nav" aria-label="Principal">
          <div className="team-section">
            <span className="team-nav-label">Produto</span>
            <NavLink to="/pulse" className={navClass}><IconPulse />Pulse do time</NavLink>
            <NavLink to="/sprint" className={navClass}><IconSprint />Sprint ativo</NavLink>
            <NavLink to="/backlog" className={navClass}><IconBacklog />Backlog</NavLink>
            <NavLink to="/chat" className={navClass}>
              <IconAssistant />Assistente
              {naoVistas > 0 && (
                <span className="team-nav-pill">
                  <span aria-hidden="true">{naoVistas}</span>
                  <span className="team-sr-only"> ({naoVistas} {naoVistas === 1 ? 'triagem não vista' : 'triagens não vistas'})</span>
                </span>
              )}
            </NavLink>
            <NavLink to="/decisoes" className={navClass}>
              <IconCheck />Decisões
              {aDecidir > 0 && (
                <span className="team-nav-pill">
                  <span aria-hidden="true">{aDecidir}</span>
                  <span className="team-sr-only"> ({aDecidir} {aDecidir === 1 ? 'decisão aguardando você' : 'decisões aguardando você'})</span>
                </span>
              )}
            </NavLink>
          </div>
          <div className="team-section">
            <span className="team-nav-label">Engenharia</span>
            <NavLink to="/agentes" className={navClass}><IconAgents />Board dos agentes</NavLink>
          </div>
          {podeVerTime(me.data) && (
            <div className="team-section">
              <span className="team-nav-label">Gestão</span>
              <NavLink to="/time" className={navClass}><IconTeam />Time</NavLink>
            </div>
          )}
        </nav>
        <div className="team-foot">
          <div className="team-sync">
            <span className={`team-conn${ts.isSuccess ? '' : ' off'}`}>
              <span aria-hidden="true" className={`team-dot${ts.isSuccess ? ' team-dot-live' : ''}`} />
              {ts.isSuccess ? 'servidor do time conectado' : ts.isPending ? 'conectando ao servidor do time…' : 'sem conexão com o servidor do time'}
            </span>
            {ts.isSuccess && <span className="team-count">{ts.data.members} membros · {ts.data.devices_synced} nobred sincronizados</span>}
          </div>
          <div className="team-user">
            <Avatar id={me.data.id} name={me.data.name} />
            <span className="team-me">{me.data.name}</span>
            <Button size="sm" variant="ghost" icon={<IconLogout size={14} />} onClick={logout}>Sair</Button>
          </div>
          {logoutError && <span role="alert" className="team-logout-error">{logoutError}</span>}
        </div>
      </aside>
      <div className="team-col">
        <header className="team-topbar">
          <div className="team-topbar-left">
            <button type="button" className="team-icon-btn team-menu-btn" aria-label="Abrir menu" aria-expanded={menu} aria-controls="team-sidebar"
              onClick={() => setMenu((m) => !m)}>
              <IconMenu size={17} />
            </button>
            <button type="button" className="team-search-trigger" aria-label="Buscar" aria-keyshortcuts="Control+K Meta+K" aria-haspopup="dialog"
              onClick={() => setPalette(true)}>
              <IconSearch size={14} />
              <span className="team-search-label">Buscar tela ou card…</span>
              <span className="team-kbd" aria-hidden="true">{atalho}</span>
            </button>
          </div>
          <div className="team-topbar-right">
            <button type="button" className="team-icon-btn" aria-label={theme === 'dark' ? 'Mudar para o tema claro' : 'Mudar para o tema escuro'} onClick={toggle}>
              {theme === 'dark' ? <IconSun size={15} /> : <IconMoon size={15} />}
              <span className="team-hide-sm" aria-hidden="true">{theme === 'dark' ? 'Claro' : 'Escuro'}</span>
            </button>
            <InboxBell />
            {podeCriarItem(me.data) && (
              <Link to="/novo" className={buttonClass('primary')}><IconPlus size={15} />Nova história</Link>
            )}
          </div>
        </header>
        <main className="team-content">
          <Outlet />
        </main>
      </div>
      {palette && <CommandPalette me={me.data} onClose={() => setPalette(false)} />}
    </div>
  )
}
