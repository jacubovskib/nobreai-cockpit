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
import { Ask } from '../pages/knowledge/Ask'
import { Chat } from '../pages/knowledge/Chat'
import { Explore } from '../pages/knowledge/Explore'
import { Graph } from '../pages/knowledge/Graph'
import { Inbox } from '../pages/knowledge/Inbox'
import { Sources } from '../pages/knowledge/Sources'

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
        <Route path="conhecimento" element={<Knowledge />}>
          <Route index element={<Graph />} />
          <Route path="explorar" element={<Explore />} />
          <Route path="curadoria" element={<Explore />} />
          <Route path="conversar" element={<Chat />} />
          <Route path="pergunte" element={<Ask />} />
          <Route path="inbox" element={<Inbox />} />
          <Route path="revisar" element={<Inbox />} />
          <Route path="fontes" element={<Sources />} />
          <Route path="base" element={<Sources />} />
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
