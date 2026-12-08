import { windowView } from './usage'

describe('windowView', () => {
  it('sem leitura quando não há janela', () => {
    expect(windowView(undefined)).toEqual({ label: 'sem leitura', pct: null })
    expect(windowView(null)).toEqual({ label: 'sem leitura', pct: null })
  })

  it('leitura vencida nunca mostra o percentual antigo', () => {
    expect(windowView({ used_pct: 92, expired: true })).toEqual({ label: 'sem leitura', pct: null })
  })

  it('reinício já passado pelo relógio também é sem leitura', () => {
    expect(windowView({ used_pct: 40, resets_at: '2026-12-08T10:00:00Z' }, Date.parse('2026-12-08T11:00:00Z'))).toEqual({ label: 'sem leitura', pct: null })
  })

  it('leitura válida mostra o percentual arredondado', () => {
    expect(windowView({ used_pct: 8 })).toEqual({ label: '8%', pct: 8 })
    expect(windowView({ used_pct: 17.6, resets_at: '2026-12-08T12:00:00Z' }, Date.parse('2026-12-08T11:00:00Z'))).toEqual({ label: '18%', pct: 17.6 })
  })
})
