import { NavLink, Outlet } from 'react-router-dom'
import { useKnowledgeDocuments, useKnowledgeStatus } from '../api/knowledge'
import { useMemories } from '../api/queries'
import { useProjectFilter, useWithProject } from '../app/project'
import { btn, btnPrimary } from './card/shared'
import { closePackDrawer, openCapture, openPackDrawer, useCaptureState } from './knowledge/captureStore'
import { Pack } from './knowledge/Pack'
import { usePack } from './knowledge/packStore'

// Second Brain 2.0 (/conhecimento): sub-header horizontal sem dupla sidebar,
// abrindo direto no Grafo de Conhecimento (Órbita Focal + Fluxo & Linhagem),
// com Pacote sob demanda em gaveta flutuante.
export function Knowledge() {
  const withProject = useWithProject()
  const { projectId, root, app } = useProjectFilter()
  const statusQ = useKnowledgeStatus()
  const inboxDocsQ = useKnowledgeDocuments({ status: 'para_revisar' })
  const memQ = useMemories(projectId, root !== null && app === null)
  const pack = usePack()
  const cap = useCaptureState()

  const candMem = (memQ.data ?? []).filter((m) => m.status === 'candidata').length
  const docReview = inboxDocsQ.data?.length ?? statusQ.data?.to_review ?? 0
  const inboxCount = docReview + candMem

  const links: { to: string; label: string; end?: boolean; badge?: number }[] = [
    { to: '/conhecimento', label: '✦ Grafo', end: true },
    { to: '/conhecimento/explorar', label: 'Explorar' },
    { to: '/conhecimento/conversar', label: 'Conversar' },
    { to: '/conhecimento/inbox', label: 'Inbox', badge: inboxCount },
    { to: '/conhecimento/fontes', label: 'Fontes' },
  ]

  return (
    <div className="sb-shell">
      <header className="sb-header">
        <div className="sb-title-row">
          <h1 className="sb-title">Second Brain</h1>
          <nav aria-label="Second Brain" className="sb-tabs">
            {links.map((l) => (
              <NavLink
                key={l.to}
                to={withProject(l.to)}
                end={l.end}
                className={({ isActive }) => `sb-tab ${isActive ? 'active' : ''}`}
              >
                <span>{l.label}</span>
                {l.badge !== undefined && l.badge > 0 && (
                  <span className="sb-tab-badge">{l.badge}</span>
                )}
              </NavLink>
            ))}
          </nav>
        </div>

        <div className="sb-actions">
          {pack.ids.length > 0 && (
            <button
              type="button"
              style={{ ...btn, minHeight: 32, fontSize: 12.5, borderColor: 'rgba(139,92,246,0.5)', background: 'rgba(139,92,246,0.14)', color: '#e2d9ff' }}
              onClick={openPackDrawer}
            >
              📦 Pacote ({pack.ids.length})
            </button>
          )}
          <button
            type="button"
            style={{ ...btn, minHeight: 32, fontSize: 12.5 }}
            onClick={() => openCapture({ tab: 'drop', projectId })}
          >
            ⬆ Capturar
          </button>
          <button
            type="button"
            style={{ ...btnPrimary, minHeight: 32, fontSize: 12.5 }}
            onClick={() => openCapture({ tab: 'create', projectId })}
          >
            + Novo
          </button>
        </div>
      </header>

      <div className="sb-body">
        <Outlet />
      </div>

      {cap.packOpen && (
        <div className="sb-backdrop" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) closePackDrawer() }}>
          <aside className="sb-drawer" role="dialog" aria-label="Pacote de contexto">
            <div className="sb-drawer-head">
              <strong>📦 Pacote de Contexto</strong>
              <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px' }} onClick={closePackDrawer}>✕</button>
            </div>
            <div className="sb-drawer-body">
              <Pack />
            </div>
          </aside>
        </div>
      )}
    </div>
  )
}
