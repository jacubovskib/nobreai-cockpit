import { Navigate, Route, Routes, useSearchParams } from 'react-router-dom'
import { useMe } from './queries'
import { Admin } from './pages/Admin'
import { AcceptInvite } from './pages/AcceptInvite'
import { Backlog } from './pages/Backlog'
import { Board } from './pages/Board'
import { CardPage } from './pages/CardPage'
import { Device } from './pages/Device'
import { Login } from './pages/Login'
import { NewCard } from './pages/NewCard'
import { Decisions } from './pages/Decisions'
import { ProductChat } from './pages/ProductChat'
import { Pulse } from './pages/Pulse'
import { ResetPassword } from './pages/ResetPassword'
import { Setup } from './pages/Setup'
import { Sprint } from './pages/Sprint'
import { Story } from './pages/Story'
import { Shell } from './shell/Shell'
import { voltaPara } from './ui'
import { ThemeRoot } from './useTheme'

// Quem já está logado e abre /login vai para a página de volta (por padrão, a inicial).
function LoginRoute() {
  const me = useMe(true)
  const [params] = useSearchParams()
  if (me.data) return <Navigate to={voltaPara(params)} replace />
  return <Login />
}

// A página inicial é o Pulse do time, com ou sem sprint ativo.
const Home = () => <Navigate to="/pulse" replace />

const Soon = ({ text }: { text: string }) => <p className="placeholder">{text}</p>

export function App() {
  // A raiz do tema envolve todas as rotas, inclusive login, setup e convite.
  return (
    <ThemeRoot>
      <Routes>
        <Route path="/login" element={<LoginRoute />} />
        <Route path="/setup" element={<Setup />} />
        <Route path="/convite/:token" element={<AcceptInvite />} />
        <Route path="/redefinir/:token" element={<ResetPassword />} />
        <Route element={<Shell />}>
          <Route path="/" element={<Home />} />
          <Route path="/pulse" element={<Pulse />} />
          <Route path="/agentes" element={<Board />} />
          <Route path="/sprint" element={<Sprint />} />
          <Route path="/backlog" element={<Backlog />} />
          <Route path="/chat" element={<ProductChat />} />
          <Route path="/decisoes" element={<Decisions />} />
          <Route path="/card/:key" element={<CardPage />} />
          <Route path="/historia/:key" element={<Story />} />
          <Route path="/dispositivo" element={<Device />} />
          <Route path="/novo" element={<NewCard />} />
          <Route path="/time" element={<Admin />} />
          <Route path="*" element={<Soon text="Página não encontrada." />} />
        </Route>
      </Routes>
    </ThemeRoot>
  )
}
