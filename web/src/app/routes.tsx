import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { Layout } from './Layout'
import { Placeholder } from '../pages/Placeholder'
import { ControlRoom } from '../pages/ControlRoom'
import { Board } from '../pages/Board'
import { CardsList } from '../pages/CardsList'
import { CardPage } from '../pages/CardPage'
import { Analytics } from '../pages/Analytics'
import { Config } from '../pages/Config'
import { Prompts } from '../pages/Prompts'
import { Memories } from '../pages/Memories'
import { Worktrees } from '../pages/Worktrees'
import { WorktreeDetailPage } from '../pages/WorktreeDetail'
import { Terminals } from '../pages/Terminals'
import { Projects } from '../pages/Projects'
import { ProjectPage } from '../pages/ProjectPage'
import { Knowledge } from '../pages/Knowledge'
import { Base } from '../pages/knowledge/Base'
import { Curation } from '../pages/knowledge/Curation'
import { Review } from '../pages/knowledge/Review'

// KeepSearch redireciona levando a query (?projeto=…): link antigo de /memorias
// cai em /conhecimento/memorias com o mesmo filtro.
function KeepSearch({ to }: { to: string }) {
  const location = useLocation()
  return <Navigate to={to + location.search} replace />
}

export function AppRoutes() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<ControlRoom />} />
        <Route path="board" element={<Board />} />
        <Route path="cards" element={<CardsList />} />
        <Route path="cards/:key" element={<CardPage />} />
        <Route path="projetos" element={<Projects />} />
        <Route path="projetos/:id" element={<ProjectPage />} />
        <Route path="worktrees" element={<Worktrees />} />
        <Route path="worktrees/detalhe" element={<WorktreeDetailPage />} />
        <Route path="terminals" element={<Terminals />} />
        <Route path="prompts" element={<Prompts />} />
        {/* Pergunte chega na Tarefa 18. */}
        <Route path="conhecimento" element={<Knowledge />}>
          <Route index element={<Placeholder title="Pergunte" />} />
          <Route path="curadoria" element={<Curation />} />
          <Route path="revisar" element={<Review />} />
          <Route path="base" element={<Base />} />
          <Route path="memorias" element={<Memories />} />
        </Route>
        <Route path="memorias" element={<KeepSearch to="/conhecimento/memorias" />} />
        <Route path="analytics" element={<Analytics />} />
        <Route path="config" element={<Config />} />
        <Route path="*" element={<Placeholder title="Página não encontrada" />} />
      </Route>
    </Routes>
  )
}
