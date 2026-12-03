import { Outlet } from 'react-router-dom'
import { Rail } from './knowledge/Rail'
import { muted } from './card/shared'

// A página Second Brain (/conhecimento): o trilho à esquerda e a tela
// escolhida à direita (Pergunte, Curadoria, Base, Revisar ou Memórias).
export function Knowledge() {
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20, maxWidth: 1280 }}>
      <header>
        <h1 style={{ fontSize: 26, fontWeight: 600, letterSpacing: '-0.02em' }}>Second Brain</h1>
        <p style={{ ...muted, margin: '4px 0 0' }}>A curadoria do Confluence e as memórias dos agentes, guardadas nesta máquina.</p>
      </header>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 24, alignItems: 'flex-start' }}>
        <div style={{ flex: '1 1 200px', maxWidth: 260 }}><Rail /></div>
        <div style={{ flex: '999 1 480px', minWidth: 0 }}><Outlet /></div>
      </div>
    </div>
  )
}
