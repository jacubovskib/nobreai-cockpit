import React from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
// O CSS de base entra antes do App: as folhas de cada tela (importadas pelas páginas)
// precisam vir depois no bundle para vencer as primitivas de mesma especificidade.
import '../styles/tokens.css'
import './theme.css'
import './styles/base.css'
import './styles/shell.css'
import { App } from './App'

const queryClient = new QueryClient({
  defaultOptions: { queries: { staleTime: 5000, refetchOnWindowFocus: true } },
})

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </React.StrictMode>,
)
