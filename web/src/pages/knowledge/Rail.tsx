import { NavLink } from 'react-router-dom'
import { useWithProject } from '../../app/project'
import { useKnowledgeStatus } from '../../api/knowledge'
import { SourceFooter } from './SourceFooter'

// O trilho do Second Brain: as telas, com Revisar contando as páginas Para
// revisar (sem número quando não há nenhuma), e o estado da fonte no pé. Os
// links levam o filtro de projeto do topo.
export function Rail() {
  const withProject = useWithProject()
  const toReview = useKnowledgeStatus().data?.to_review ?? 0
  const links: { to: string; label: string; end?: boolean }[] = [
    { to: '/conhecimento', label: 'Pergunte', end: true },
    { to: '/conhecimento/curadoria', label: 'Curadoria' },
    { to: '/conhecimento/base', label: 'Base' },
    { to: '/conhecimento/revisar', label: toReview > 0 ? `Revisar ${toReview}` : 'Revisar' },
    { to: '/conhecimento/memorias', label: 'Memórias' },
  ]
  return (
    <aside style={{ display: 'flex', flexDirection: 'column', gap: 16, minWidth: 0 }}>
      <nav aria-label="Second Brain" className="nav">
        {links.map((l) => (
          <NavLink key={l.to} to={withProject(l.to)} end={l.end} className={({ isActive }) => (isActive ? 'active' : '')}>
            {l.label}
          </NavLink>
        ))}
      </nav>
      <SourceFooter />
    </aside>
  )
}
