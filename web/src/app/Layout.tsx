import type { ReactNode } from 'react'
import { Link, NavLink, Outlet } from 'react-router-dom'
import { useCompanies, useHealth, useMarkTeamNotificationRead, useProjects, useSettings, useTeam, useTeamNotifications } from '../api/queries'
import type { Company, Project } from '../api/types'
import { useProjectFilter, withProject } from './project'
import { useStream } from '../api/useStream'
import { useTerminalSound } from '../sound/useTerminalSound'
import { CurrencyContext } from '../ui/currency'
import { Markdown } from '../ui/Markdown'
import { HeaderBar } from './HeaderBar'
import { CaptureDrawer } from '../pages/knowledge/CaptureDrawer'

const svgProps = {
  width: 18, height: 18, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor',
  strokeWidth: 1.8, strokeLinecap: 'round' as const, strokeLinejoin: 'round' as const, 'aria-hidden': true,
}

// Rótulo e cor (ícone) do aviso da caixa de entrada do time, por tipo.
const inboxKinds: Record<string, { label: string; color: string }> = {
  card_assigned: { label: 'Card atribuído', color: 'var(--ok)' },
  card_unassigned: { label: 'Card reatribuído', color: 'var(--text-2)' },
  card_canceled: { label: 'Card cancelado', color: 'var(--err)' },
  scope_changed: { label: 'Escopo mudou', color: '#E5A339' },
  question_to_dev: { label: 'Pergunta para você', color: '#3987E5' },
  question_to_product: { label: 'Pergunta para produto', color: '#3987E5' },
  question_answered: { label: 'Pergunta respondida', color: '#3987E5' },
  ready_for_review: { label: 'Pronto para revisão', color: 'var(--ok)' },
  blocked: { label: 'Bloqueado', color: 'var(--err)' },
}

const GLOBAL_NAV: { to: string; label: string; end?: boolean; icon: ReactNode }[] = [
  {
    to: '/', label: 'Overview', end: true,
    icon: <svg {...svgProps}><rect x="3" y="3" width="7" height="7" rx="1.5" /><rect x="14" y="3" width="7" height="7" rx="1.5" /><rect x="3" y="14" width="7" height="7" rx="1.5" /><rect x="14" y="14" width="7" height="7" rx="1.5" /></svg>,
  },
  {
    to: '/board', label: 'Board',
    icon: <svg {...svgProps}><rect x="3" y="4" width="5" height="16" rx="1.5" /><rect x="10" y="4" width="5" height="10" rx="1.5" /><rect x="17" y="4" width="4" height="13" rx="1.5" /></svg>,
  },
]

const SCOPED_NAV: { to: string; label: string; end?: boolean; icon: ReactNode }[] = [
  {
    to: '/cards', label: 'Cards',
    icon: <svg {...svgProps}><rect x="4" y="3" width="16" height="18" rx="2" /><path d="M8 8h8M8 12h8M8 16h5" /></svg>,
  },
  {
    to: '/projetos', label: 'Projetos',
    icon: <svg {...svgProps}><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" /></svg>,
  },
  {
    to: '/worktrees', label: 'Worktrees',
    icon: <svg {...svgProps}><circle cx="6" cy="5" r="2" /><circle cx="6" cy="19" r="2" /><circle cx="18" cy="8" r="2" /><path d="M6 7v10M18 10c0 4-6 3-12 7" /></svg>,
  },
  {
    to: '/terminals', label: 'Terminais',
    icon: <svg {...svgProps}><rect x="3" y="4" width="18" height="16" rx="2" /><path d="M7 9l3 3-3 3M12 15h5" /></svg>,
  },
  {
    to: '/prompts', label: 'Prompts',
    icon: <svg {...svgProps}><path d="M4 5h16v11H10l-6 4z" /><path d="M8 9h8M8 12h5" /></svg>,
  },
  {
    to: '/conhecimento', label: 'Second Brain',
    icon: <svg {...svgProps}><path d="M6 3h12v18l-6-4-6 4z" /><path d="M9 8h6M9 11h4" /></svg>,
  },
  {
    to: '/analytics', label: 'Analytics',
    icon: <svg {...svgProps}><path d="M4 20V10M10 20V4M16 20v-7M22 20H2" /></svg>,
  },
  {
    to: '/config', label: 'Configuração',
    icon: <svg {...svgProps}><circle cx="12" cy="12" r="3" /><path d="M12 2v3M12 19v3M2 12h3M19 12h3M4.9 4.9l2.1 2.1M17 17l2.1 2.1M4.9 19.1L7 17M17 7l2.1-2.1" /></svg>,
  },
]

// A API manda a tag com o "v" (v0.1.0), "dev" ou a saída do git describe.
// Só põe o "v" quando a versão começa com dígito.
function versionLabel(v: string): string {
  return /^\d/.test(v) ? `v${v}` : v
}

function DaemonStatus() {
  const { data, isError, isPending } = useHealth()
  const team = useTeam()
  const ts = team.data?.status
  const teamLine = ts?.connected && !ts.revoked && ts.member?.name
    ? <Link to="/config#time" style={{ fontSize: 12, color: 'var(--text-2)', textDecoration: 'none' }}>Time: {ts.member.name}</Link>
    : ts?.revoked
      ? <Link to="/config#time" style={{ fontSize: 12, color: 'var(--warn)', textDecoration: 'none' }}>Time: reconectar</Link>
      : null
  if (isPending) return <div className="daemon" aria-live="polite"><span className="daemon-status">verificando…</span></div>
  if (isError || !data?.ok) {
    return (
      <div className="daemon down" role="status">
        <div className="daemon-status">
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><circle cx="5" cy="5" r="4" fill="var(--err)" /></svg>
          nobred fora do ar
        </div>
      </div>
    )
  }
  return (
    <div className="daemon" role="status">
      <div className="daemon-status">
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><circle cx="5" cy="5" r="4" fill="var(--ok)" /></svg>
        nobred ativo
      </div>
      <span className="mono">127.0.0.1:7420 · {versionLabel(data.version)}</span>
      {teamLine}
    </div>
  )
}

// Primeiro select: principais e soltos, por nome. Os sub-projetos ficam no segundo select.
function rootProjects(list: Project[]): Project[] {
  const ids = new Set(list.map((p) => p.id))
  return list.filter((p) => p.parent_id == null || !ids.has(p.parent_id)).sort((a, b) => a.name.localeCompare(b.name))
}

const selectStyle = { width: '100%', minHeight: 44, padding: '0 10px', borderRadius: 8, border: '1px solid #2E333E', background: 'var(--surface)', color: 'var(--text)', font: 'inherit' } as const

export function Layout() {
  useStream()
  useTerminalSound()
  const settings = useSettings()
  const notificationsQ = useTeamNotifications()
  const markNotifRead = useMarkTeamNotificationRead()
  const unreadNotifications = Array.isArray(notificationsQ.data) ? notificationsQ.data.filter((n) => !n.read_at) : []
  // Toda tela abaixo mostra custo na moeda configurada (Money/useMoney).
  const projects = useProjects()
  const companiesQ = useCompanies()
  const companies = Array.isArray(companiesQ.data)
    ? companiesQ.data.filter((c): c is Company => c != null && typeof c.id === 'number' && Array.isArray(c.allowed_providers))
    : []
  const { companyId, visibleProjects, root, app, setCompanyId, setProjectId, setApp } = useProjectFilter()
  const hasLoose = (projects.data ?? []).some((p) => p.parent_id == null && p.company_id == null)
  const children = root ? (projects.data ?? []).filter((p) => p.parent_id === root.id).sort((a, b) => a.name.localeCompare(b.name)) : []
  const currency = { currency: settings.data?.currency, rate: settings.data?.brl_rate }
  return (
    <CurrencyContext.Provider value={currency}>
    <div className="shell">
      <nav className="sidebar" aria-label="Principal">
        <div className="brand">
          <svg width="28" height="28" viewBox="0 0 28 28" aria-hidden="true">
            <rect x="1" y="1" width="26" height="26" rx="7" fill="#E8EAEE" />
            <path d="M8 19 L20 9" stroke="#0E1014" strokeWidth="3" strokeLinecap="round" />
            <circle cx="20" cy="9" r="2.5" fill="#0E1014" />
          </svg>
          <div style={{ display: 'flex', flexDirection: 'column' }}>
            <span className="brand-name">NobreAI OS</span>
            <span className="brand-sub">pessoal · local</span>
          </div>
        </div>
        <div className="nav">
          {GLOBAL_NAV.map((n) => (
            <NavLink key={n.to} to={withProject(n.to, root ? root.id : null, app, companyId)} end={n.end} className={({ isActive }) => (isActive ? 'active' : '')}>
              {n.icon}
              {n.label}
            </NavLink>
          ))}
        </div>
        <div style={{ padding: '12px 12px 4px', borderTop: '1px solid var(--border)' }}>
          {(companies.length > 1 || (companies.length === 1 && hasLoose) || companyId !== null) && (
            <select
              aria-label="Espaço"
              value={companyId === null ? '' : String(companyId)}
              onChange={(e) => {
                const v = e.target.value
                setCompanyId(v === '' ? null : v === 'none' ? 'none' : Number(v))
              }}
              style={{ ...selectStyle, marginBottom: 8 }}
            >
              <option value="">Todos os espaços</option>
              {companies.map((c) => (
                <option key={c.id} value={c.id}>{c.name}</option>
              ))}
              {hasLoose && <option value="none">Sem espaço</option>}
            </select>
          )}
          <select
            aria-label="Projeto"
            value={root?.id ?? ''}
            onChange={(e) => setProjectId(e.target.value === '' ? null : Number(e.target.value))}
            style={selectStyle}
          >
            <option value="">Todos os projetos</option>
            {rootProjects(visibleProjects).map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
          {children.length > 0 && (
            <select
              aria-label="App"
              value={app ?? ''}
              onChange={(e) => setApp(e.target.value === '' ? null : e.target.value === 'geral' ? 'geral' : Number(e.target.value))}
              style={{ ...selectStyle, marginTop: 8 }}
            >
              <option value="">Todos</option>
              <option value="geral">geral (raiz)</option>
              {children.map((c) => (
                <option key={c.id} value={c.id}>{c.name}</option>
              ))}
            </select>
          )}
        </div>
        <div className="nav">
          {SCOPED_NAV.map((n) => (
            <NavLink key={n.to} to={withProject(n.to, root ? root.id : null, app, companyId)} end={n.end} className={({ isActive }) => (isActive ? 'active' : '')}>
              {n.icon}
              {n.label}
            </NavLink>
          ))}
        </div>
        <DaemonStatus />
      </nav>
      <div className="content">
        {settings.data?.demo && (
          <div className="demo-banner" role="status">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
              <path d="M12 3 L22 20 H2 Z" /><path d="M12 10v4M12 17v.5" />
            </svg>
            Dados de demonstração
          </div>
        )}
        <HeaderBar />
        <main className="main">
          {unreadNotifications.length > 0 && (
            <div role="status" style={{ marginBottom: 16, display: 'flex', flexDirection: 'column', gap: 8 }}>
              {unreadNotifications.map((n) => {
                const triage = !n.kind || n.kind === 'triage'
                const info = inboxKinds[n.kind] ?? { label: 'Aviso do time', color: 'var(--text-2)' }
                return (
                <div
                  key={n.id}
                  style={{
                    padding: '12px 14px',
                    borderRadius: 10,
                    border: !triage ? '1px solid #2E333E' : n.status === 'done' ? '1px solid var(--ok)' : n.status === 'error' ? '1px solid var(--err)' : '1px solid #2E333E',
                    background: 'var(--surface)',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <strong>
                      {triage ? (
                        <>
                          {n.card_key} · {n.title}
                          {n.project_name ? ` (${n.project_name})` : ''}
                        </>
                      ) : (
                        <>
                          <span aria-hidden="true" style={{ color: info.color }}>● </span>
                          {n.title}
                          {n.card_key ? ` · ${n.card_key}` : ''}
                        </>
                      )}
                    </strong>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                      <span style={{ fontSize: 12, color: triage ? (n.status === 'done' ? 'var(--ok)' : n.status === 'error' ? 'var(--err)' : 'var(--text-2)') : info.color }}>
                        {!triage
                          ? info.label
                          : n.status === 'done'
                            ? 'Resumo do agente pronto'
                            : n.status === 'error'
                              ? 'Erro ao gerar resumo'
                              : 'Agente analisando repositório…'}
                      </span>
                      <button
                        type="button"
                        onClick={() => markNotifRead.mutate(n.id)}
                        style={{
                          padding: '4px 10px',
                          borderRadius: 6,
                          border: '1px solid #2E333E',
                          background: 'transparent',
                          color: 'var(--text)',
                          cursor: 'pointer',
                          fontSize: 12,
                        }}
                      >
                        Dispensar
                      </button>
                    </div>
                  </div>
                  {n.requested_by && (
                    <span style={{ fontSize: 12, color: 'var(--text-2)' }}>Enviado por {n.requested_by}</span>
                  )}
                  {n.summary && (
                    <div style={{ marginTop: 4 }}><Markdown text={n.summary} /></div>
                  )}
                  {n.error && (
                    <div style={{ fontSize: 13, color: 'var(--err)' }}>{n.error}</div>
                  )}
                </div>
                )
              })}
            </div>
          )}
          <Outlet />
        </main>
        <CaptureDrawer />
      </div>
    </div>
    </CurrencyContext.Provider>
  )
}
