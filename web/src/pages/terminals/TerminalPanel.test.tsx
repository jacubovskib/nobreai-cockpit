import '@testing-library/jest-dom/vitest'
import { forwardRef, useImperativeHandle } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { TerminalInfo } from '../../api/terminals'
import type { TerminalHandle, TerminalViewProps } from '../../ui/TerminalView'
import { TerminalPanel, type TerminalPanelProps } from './TerminalPanel'
import { resetDrafts, saveText } from './inputDrafts'

let last: TerminalViewProps | null = null
vi.mock('../../ui/LazyTerminalView', () => ({
  LazyTerminalView: forwardRef<TerminalHandle, TerminalViewProps>(function Fake(props, ref) {
    last = props
    useImperativeHandle(ref, () => ({ setReadonly: vi.fn(), kill: vi.fn(), fit: vi.fn(), reconnect: vi.fn(), holdFit: vi.fn(), releaseFit: vi.fn() }))
    return <div data-testid="fake-term" />
  }),
}))

const term = (o: Partial<TerminalInfo> = {}): TerminalInfo => ({
  id: 't1', card_key: 'NAC-7', agent: 'claude', origin: 'cockpit', title: '', pid: 1,
  started_at: new Date().toISOString(), ended_at: null, exit_code: null, cols: 120, rows: 40, clients: 1, ...o,
})

function setup(over: Partial<TerminalPanelProps> = {}) {
  const props: TerminalPanelProps = { t: term(), project: null, projects: [], cardKey: 'NAC-7', ctxPct: null, ctxLimit: 80, escCloses: true, onClose: vi.fn(), ...over }
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ui = (p: TerminalPanelProps) => <QueryClientProvider client={qc}><MemoryRouter><TerminalPanel {...p} /></MemoryRouter></QueryClientProvider>
  const r = render(ui(props))
  return { props, ...r, rerenderWith: (o: Partial<TerminalPanelProps>) => r.rerender(ui({ ...props, ...o })) }
}

beforeEach(() => {
  last = null
  resetDrafts()
  vi.stubGlobal('fetch', vi.fn(async () => new Response('[]', { status: 200 })))
})

describe('TerminalPanel', () => {
  it('é um diálogo com o nome do agente e mostra agente, card e ao vivo', () => {
    setup()
    const d = screen.getByRole('dialog', { name: 'Terminal Claude Code' })
    expect(d).toHaveAttribute('aria-modal', 'true')
    expect(d).toHaveTextContent('Claude Code')
    expect(d).toHaveTextContent('NAC-7')
    expect(d).toHaveTextContent('ao vivo')
  })

  it('terminal da plataforma: fitOnOpen e restoreOnClose, sem readonly', () => {
    setup()
    expect(last?.fitOnOpen).toBe(true)
    expect(last?.readonly).toBeFalsy()
    expect(last?.grid).toBe(true)
    // O tamanho devolvido vem do socket (primeiro info), não do TerminalInfo da lista.
    expect(last?.restoreOnClose).toBe(true)
    expect(last).not.toHaveProperty('restoreSize')
    expect(document.querySelector('[data-interactive="1"]')).not.toBeNull()
  })

  it('nobre run: readonly e maxFont 22, sem fitOnOpen nem restoreOnClose', () => {
    setup({ t: term({ origin: 'nobre run' }) })
    expect(last?.readonly).toBe(true)
    expect(last?.maxFont).toBe(22)
    expect(last?.fitOnOpen).toBeFalsy()
    expect(last?.restoreOnClose).toBeFalsy()
  })

  it('terminal já encerrado ao abrir: só assistindo, sem ajuste nem devolução', () => {
    setup({ t: term({ ended_at: new Date().toISOString(), exit_code: 0 }) })
    expect(last?.readonly).toBe(true)
    expect(last?.maxFont).toBe(22)
    expect(last?.fitOnOpen).toBeFalsy()
    expect(last?.restoreOnClose).toBeFalsy()
    expect(document.querySelector('[data-interactive="1"]')).toBeNull()
  })

  it('terminal que encerra com o painel aberto não troca as props da view (não reconecta)', () => {
    const { rerenderWith } = setup()
    rerenderWith({ t: term({ ended_at: new Date().toISOString(), exit_code: 0 }) })
    expect(last?.readonly).toBeFalsy()
    expect(last?.fitOnOpen).toBe(true)
  })

  it('o fundo escurecido cobre a janela toda, atrás do painel, e fecha ao clicar', () => {
    const { props } = setup()
    const bg = screen.getByTestId('painel-fundo')
    expect(bg.style.position).toBe('fixed')
    expect(bg.style.inset).toBe('0px')
    expect(bg.style.background).toBe('rgba(0, 0, 0, 0.5)')
    expect(screen.getByRole('dialog')).not.toContainElement(bg)
    fireEvent.click(bg)
    expect(props.onClose).toHaveBeenCalledOnce()
  })

  it('Fechar chama onClose', () => {
    const { props } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Fechar' }))
    expect(props.onClose).toHaveBeenCalledOnce()
  })

  it('Esc fecha, exceto com escCloses falso, foco no terminal ou evento já tratado', () => {
    const a = setup()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(a.props.onClose).toHaveBeenCalledOnce()
    a.unmount()

    const b = setup({ escCloses: false })
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(b.props.onClose).not.toHaveBeenCalled()
    b.unmount()

    const c = setup()
    const inner = document.querySelector('[data-interactive="1"]') as HTMLElement
    expect(inner).not.toBeNull()
    fireEvent.keyDown(inner, { key: 'Escape' })
    expect(c.props.onClose).not.toHaveBeenCalled()
    c.unmount()

    const d = setup()
    const ev = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true })
    ev.preventDefault()
    window.dispatchEvent(ev)
    expect(d.props.onClose).not.toHaveBeenCalled()
  })

  it('terminal encerrado: sem barra e com o código', () => {
    setup({ t: term({ ended_at: new Date().toISOString(), exit_code: 3 }) })
    expect(screen.getByText('encerrado (código 3)')).toBeInTheDocument()
    expect(screen.queryByLabelText(/Enviar ao agente/)).toBeNull()
  })

  it('terminal vivo mostra a barra', () => {
    setup()
    expect(screen.getByLabelText('Enviar ao agente Claude Code')).toBeInTheDocument()
  })

  it('a barra parte do rascunho salvo', () => {
    saveText('t1', 'rascunho do tile')
    setup()
    expect(screen.getByDisplayValue('rascunho do tile')).toBeInTheDocument()
  })

  it('o foco vai para a barra ao abrir', () => {
    setup()
    expect(screen.getByLabelText('Enviar ao agente Claude Code')).toHaveFocus()
  })

  it('sem barra (encerrado) o foco vai para Fechar', () => {
    setup({ t: term({ ended_at: new Date().toISOString(), exit_code: 0 }) })
    expect(screen.getByRole('button', { name: 'Fechar' })).toHaveFocus()
  })

  it('Esc com foco num filho aninhado do terminal interativo não fecha', () => {
    const { props, container } = setup()
    const inner = document.createElement('textarea')
    container.ownerDocument.querySelector('[data-interactive="1"]')!.appendChild(inner)
    inner.focus()
    fireEvent.keyDown(inner, { key: 'Escape' })
    expect(props.onClose).not.toHaveBeenCalled()
  })

  it('Tab prende o foco no diálogo', () => {
    setup()
    const close = screen.getByRole('button', { name: 'Fechar' })
    const dialog = screen.getByRole('dialog')
    const items = Array.from(dialog.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input, textarea, [tabindex]')).filter((e) => e.tabIndex >= 0)
    const first = items[0]
    const last = items[items.length - 1]
    last.focus()
    fireEvent.keyDown(last, { key: 'Tab' })
    expect(first).toHaveFocus()
    fireEvent.keyDown(first, { key: 'Tab', shiftKey: true })
    expect(last).toHaveFocus()
    close.focus()
    expect(dialog).toContainElement(document.activeElement as HTMLElement)
  })

  it('Tab dentro do terminal interativo não é interceptado', () => {
    setup()
    const inner = document.createElement('textarea')
    document.querySelector('[data-interactive="1"]')!.appendChild(inner)
    inner.focus()
    const notPrevented = fireEvent.keyDown(inner, { key: 'Tab' })
    expect(notPrevented).toBe(true)
  })

  it('ao desmontar devolve o foco ao elemento de antes', () => {
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    const { unmount } = setup()
    expect(opener).not.toHaveFocus()
    unmount()
    expect(opener).toHaveFocus()
    opener.remove()
  })
})
