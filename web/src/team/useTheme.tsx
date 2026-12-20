import { createContext, useCallback, useContext, useState, type ReactNode } from 'react'

export type Theme = 'dark' | 'light'
export const THEME_KEY = 'nobre-teams-theme'

function lerTema(): Theme {
  try {
    return localStorage.getItem(THEME_KEY) === 'light' ? 'light' : 'dark'
  } catch {
    return 'dark'
  }
}

const Ctx = createContext<{ theme: Theme; toggle: () => void }>({ theme: 'dark', toggle: () => {} })

// Raiz do time: guarda o tema e pinta o fundo. Os tokens só existem dentro dela,
// por isso diálogos e popovers são renderizados no lugar, sem portal para o body.
export function ThemeRoot({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState<Theme>(lerTema)
  const toggle = useCallback(() => {
    setTheme((t) => {
      const next: Theme = t === 'dark' ? 'light' : 'dark'
      try { localStorage.setItem(THEME_KEY, next) } catch { /* sem armazenamento: só não lembra */ }
      return next
    })
  }, [])
  return (
    <Ctx.Provider value={{ theme, toggle }}>
      <div className="team-root" data-theme={theme}>{children}</div>
    </Ctx.Provider>
  )
}

export const useTheme = () => useContext(Ctx)
