import { render, screen } from '@testing-library/react'
import { Markdown } from './Markdown'

describe('Markdown', () => {
  it('renderiza títulos, negrito, itálico, código inline, listas e bloco de código', () => {
    const md = [
      '## Impacto técnico',
      '',
      'Ajustar **auth** com *PKCE* em `internal/api/cards.go`.',
      '',
      '- [x] Criar migração',
      '- [ ] Atualizar UI',
      '',
      '```go',
      'fmt.Println("ok")',
      '```',
      '',
      '> Observação importante',
      '',
      '| Arquivo | Ação |',
      '| --- | --- |',
      '| cards.go | editar |',
    ].join('\n')

    render(<Markdown text={md} />)
    expect(screen.getByText('Impacto técnico').tagName).toBe('H4')
    expect(screen.getByText('auth').tagName).toBe('STRONG')
    expect(screen.getByText('PKCE').tagName).toBe('EM')
    expect(screen.getByText('internal/api/cards.go').tagName).toBe('CODE')
    expect(screen.getByText('Criar migração')).toBeInTheDocument()
    expect(screen.getByText('Atualizar UI')).toBeInTheDocument()
    expect(screen.getByText('fmt.Println("ok")')).toBeInTheDocument()
    expect(screen.getByText('Observação importante')).toBeInTheDocument()
    expect(screen.getByRole('table')).toBeInTheDocument()
    expect(screen.getByText('cards.go')).toBeInTheDocument()
  })

  it('permite links https e bloqueia javascript:', () => {
    render(<Markdown text="Veja [docs](https://example.com) e [xss](javascript:alert(1))." />)
    const safe = screen.getByRole('link', { name: 'docs' })
    expect(safe).toHaveAttribute('href', 'https://example.com')
    expect(screen.queryByRole('link', { name: 'xss' })).toBeNull()
    expect(screen.getByText(/xss/)).toBeInTheDocument()
  })

  it('não trava com título sem texto nem com cerca de código fora do padrão', () => {
    const { container } = render(<Markdown text={'## \n``` js\nfim'} />)
    expect(container.textContent).toContain('fim')
  })
})
