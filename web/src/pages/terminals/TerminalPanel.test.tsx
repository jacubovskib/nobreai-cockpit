import '@testing-library/jest-dom/vitest'
import { forwardRef, useEffect, useImperativeHandle } from 'react'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { TerminalInfo } from '../../api/terminals'
import type { TerminalHandle, TerminalViewProps } from '../../ui/TerminalView'
import { TerminalPanel, type PanelTab, type TerminalPanelProps } from './TerminalPanel'
import { resetDrafts, saveText } from './inputDrafts'
import { resetSeen } from './activity'

let last: TerminalViewProps | null = null
// Montagens e desmontagens da view, por id, na ordem.
let life: string[] = []
vi.mock('../../ui/LazyTerminalView', () => ({
  LazyTerminalView: forwardRef<TerminalHandle, TerminalViewProps>(function Fake(props, ref) {
    last = props
    useEffect(() => {
      life.push(`mount ${props.id}`)
      return () => { life.push(`unmount ${props.id}`) }
    }, [props.id])
    useImperativeHandle(ref, () => ({ setReadonly: vi.fn(), fit: vi.fn(), reconnect: vi.fn(), holdFit: vi.fn(), releaseFit: vi.fn() }))
    return <div data-testid="fake-term" />
  }),
}))

const term = (o: Partial<TerminalInfo> = {}): TerminalInfo => ({
  id: 't1', card_key: 'NAC-7', agent: 'claude', origin: 'cockpit', title: '', pid: 1,
  started_at: new Date().toISOString(), ended_at: null, exit_code: null, cols: 120, rows: 40, clients: 1, ...o,
})

const tab = (t: TerminalInfo, o: Partial<PanelTab> = {}): PanelTab => ({ t, label: `Claude Code · ${t.card_key}`, project: null, cardKey: t.card_key, ctxPct: null, ...o })

// `t` monta um painel de uma aba só com esse terminal.
type Over = Partial<TerminalPanelProps> & { t?: TerminalInfo }
const withT = ({ t, ...o }: Over): Partial<TerminalPanelProps> => (t ? { tabs: [tab(t)], active: t.id, ...o } : o)

function setup(over: Over = {}) {
  const props: TerminalPanelProps = {
    tabs: [tab(term())], active: 't1', projects: [], ctxLimit: 80, escCloses: true,
    onActivate: vi.fn(), onClosed: vi.fn(), onCloseFailed: vi.fn(), onClose: vi.fn(), ...withT(over),
  }
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ui = (p: TerminalPanelProps) => <QueryClientProvider client={qc}><MemoryRouter><TerminalPanel {...p} /></MemoryRouter></QueryClientProvider>
  const r = render(ui(props))
  return { props, ...r, rerenderWith: (o: Over) => r.rerender(ui({ ...props, ...withT(o) })) }
}

const ENDED = { ended_at: new Date().toISOString(), exit_code: 0 }
const TWO = () => [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8' }))]
const dels = () => (vi.mocked(fetch).mock.calls as unknown as [string, RequestInit?][]).filter(([, i]) => i?.method === 'DELETE')

beforeEach(() => {
  last = null
  life = []
  resetSeen()
  resetDrafts()
  vi.stubGlobal('fetch', vi.fn(async () => new Response('[]', { status: 200 })))
})

describe('TerminalPanel estado', () => {
  it('mostra o selo de estado no cabeçalho e na aba; sem estado e encerrado, nenhum', () => {
    setup({ t: term({ activity: 'aguardando' }) })
    const dialog = screen.getByRole('dialog')
    const header = dialog.querySelector('header') as HTMLElement
    expect(within(header).getByText('Aguardando você')).toBeInTheDocument()
    expect(within(screen.getByRole('tab')).getByText('Aguardando você')).toBeInTheDocument()
  })

  it('terminal sem estado ou encerrado não mostra selo', () => {
    const a = setup()
    expect(screen.queryByText(/Aguardando você|Implementando|Concluído/)).toBeNull()
    a.unmount()
    setup({ t: term({ activity: 'implementando', ...ENDED }) })
    expect(screen.queryByText('Implementando')).toBeNull()
  })

  it('o prefixo só para leitor de tela leva o rótulo da aba', () => {
    setup({ t: term({ activity: 'concluido', activity_at: new Date(Date.now() + 60000).toISOString() }) })
    expect(within(screen.getByRole('tab')).getByRole('status')).toHaveTextContent('Terminal Claude Code · NAC-7: Concluído')
  })

  it('a aba ativa com terminal concluído é marcada como vista', () => {
    const t2 = term({ id: 't2', card_key: 'NAC-8', activity: 'concluido', activity_at: new Date(Date.now() - 1000).toISOString() })
    const { rerenderWith } = setup({ tabs: [tab(term()), tab(t2)], active: 't1' })
    const badge = () => within(screen.getAllByRole('tab')[1]).getByText('Concluído').closest('[role="status"]')!
    expect(badge()).not.toHaveStyle({ opacity: '0.55' })
    rerenderWith({ tabs: [tab(term()), tab(t2)], active: 't2' })
    expect(badge()).toHaveStyle({ opacity: '0.55' })
  })
})

describe('TerminalPanel', () => {
  it('é um diálogo com o rótulo do ativo e mostra agente, card e ao vivo', () => {
    setup()
    const d = screen.getByRole('dialog', { name: 'Terminal Claude Code · NAC-7' })
    expect(d).toHaveAttribute('aria-modal', 'true')
    expect(d).toHaveTextContent('Claude Code')
    expect(d).toHaveTextContent('NAC-7')
    expect(d).toHaveTextContent('ao vivo')
  })

  it('mostra a conta do Claude no cabeçalho; sem conta, nada', () => {
    const a = setup({ t: term({ account: 'nobretech' }) })
    expect(screen.getByRole('dialog')).toHaveTextContent('Conta: nobretech')
    a.unmount()
    setup()
    expect(screen.getByRole('dialog')).not.toHaveTextContent('Conta:')
  })
  it('lado a lado: o terminal da direita também mostra a conta', () => {
    setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', account: 'bravonix' }))] })
    fireEvent.click(screen.getByRole('button', { name: 'Lado a lado' }))
    expect(within(screen.getByTestId('pane-secondary')).getByText('Conta: bravonix')).toBeInTheDocument()
    expect(within(screen.getByTestId('pane-primary')).queryByText(/Conta:/)).toBeNull()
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

  describe('abas', () => {
    it('faixa de abas com aria-selected no ativo e clique troca', () => {
      const { props } = setup({ tabs: TWO(), active: 't1' })
      const strip = screen.getByRole('tablist', { name: 'Terminais' })
      const tabs = within(strip).getAllByRole('tab')
      expect(tabs.map((x) => x.textContent)).toEqual(['Claude Code · NAC-7', 'Claude Code · NAC-8'])
      expect(tabs[0]).toHaveAttribute('aria-selected', 'true')
      expect(tabs[1]).toHaveAttribute('aria-selected', 'false')
      fireEvent.click(tabs[1])
      expect(props.onActivate).toHaveBeenCalledWith('t2')
    })

    it('trocar active remonta só o corpo', () => {
      const { rerenderWith } = setup({ tabs: TWO(), active: 't1' })
      const dialog = screen.getByRole('dialog')
      expect(life).toEqual(['mount t1'])
      rerenderWith({ tabs: TWO(), active: 't2' })
      expect(screen.getByRole('dialog')).toBe(dialog)
      expect(life).toEqual(['mount t1', 'unmount t1', 'mount t2'])
      expect(last?.id).toBe('t2')
      // O corpo novo foca a sua barra.
      expect(screen.getByLabelText('Enviar ao agente Claude Code')).toHaveFocus()
    })

    it('setas trocam de aba com foco na faixa', () => {
      const { props, rerenderWith } = setup({ tabs: [...TWO(), tab(term({ id: 't3', card_key: 'NAC-9' }))], active: 't2' })
      const at = (name: RegExp) => screen.getByRole('tab', { name })
      fireEvent.keyDown(at(/NAC-8/), { key: 'ArrowRight' })
      expect(props.onActivate).toHaveBeenLastCalledWith('t3')
      fireEvent.keyDown(at(/NAC-8/), { key: 'ArrowLeft' })
      expect(props.onActivate).toHaveBeenLastCalledWith('t1')
      // A aba nova fica com o foco: a próxima seta continua na faixa.
      rerenderWith({ tabs: [...TWO(), tab(term({ id: 't3', card_key: 'NAC-9' }))], active: 't1' })
      expect(at(/NAC-7/)).toHaveFocus()
      expect(at(/NAC-7/)).toHaveAttribute('tabindex', '0')
      expect(at(/NAC-8/)).toHaveAttribute('tabindex', '-1')
    })

    it('× da aba viva confirma e fecha', async () => {
      const { props } = setup({ tabs: TWO(), active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      expect(screen.getByText('Fechar o terminal e encerrar o agente?')).toBeInTheDocument()
      // A confirmação diz de qual aba é (não necessariamente a ativa).
      expect(screen.getByTestId('fechar-aba')).toHaveTextContent(/^Claude Code · NAC-8Fechar o terminal/)
      expect(dels()).toHaveLength(0)
      fireEvent.click(screen.getByRole('button', { name: 'Sim, fechar' }))
      await waitFor(() => expect(props.onClosed).toHaveBeenCalledWith('t2'))
      expect(dels().map(([u]) => u)).toEqual(['/api/terminals/t2?remove=1'])
      expect(screen.queryByText('Fechar o terminal e encerrar o agente?')).toBeNull()
    })

    it('Cancelar tira a confirmação sem fechar', () => {
      const { props } = setup({ tabs: TWO(), active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-7' }))
      fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
      expect(screen.queryByText('Fechar o terminal e encerrar o agente?')).toBeNull()
      expect(dels()).toHaveLength(0)
      expect(props.onClosed).not.toHaveBeenCalled()
    })

    it('× da aba encerrada fecha direto', async () => {
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      expect(screen.queryByText('Fechar o terminal e encerrar o agente?')).toBeNull()
      expect(screen.queryByTestId('fechar-aba')).toBeNull()
      await waitFor(() => expect(props.onClosed).toHaveBeenCalledWith('t2'))
      expect(dels().map(([u]) => u)).toEqual(['/api/terminals/t2?remove=1'])
    })

    it('aba que encerrou aqui fecha direto, mesmo com a lista ainda viva', async () => {
      const { props } = setup()
      act(() => last!.onEnded?.())
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-7' }))
      await waitFor(() => expect(props.onClosed).toHaveBeenCalledWith('t1'))
    })

    it('erro do DELETE aparece em linha', async () => {
      vi.stubGlobal('fetch', vi.fn(async (_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Response(JSON.stringify({ error: 'daemon fora' }), { status: 502 })
        : new Response('[]', { status: 200 }))))
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const x = screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' })
      fireEvent.click(x)
      expect(await screen.findByRole('alert')).toBeInTheDocument()
      expect(props.onClosed).not.toHaveBeenCalled()
      // Outro clique tenta de novo.
      fireEvent.click(x)
      await waitFor(() => expect(dels()).toHaveLength(2))
    })

    it('Esc com a confirmação aberta só cancela; o próximo Esc fecha o painel', () => {
      const { props } = setup({ tabs: TWO(), active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      fireEvent.keyDown(window, { key: 'Escape' })
      expect(screen.queryByText('Fechar o terminal e encerrar o agente?')).toBeNull()
      expect(props.onClose).not.toHaveBeenCalled()
      fireEvent.keyDown(window, { key: 'Escape' })
      expect(props.onClose).toHaveBeenCalledOnce()
      expect(dels()).toHaveLength(0)
    })

    it('a confirmação some quando o terminal encerra sozinho', () => {
      const { rerenderWith } = setup({ tabs: TWO(), active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      expect(screen.getByText('Fechar o terminal e encerrar o agente?')).toBeInTheDocument()
      rerenderWith({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      expect(screen.queryByText('Fechar o terminal e encerrar o agente?')).toBeNull()
      expect(dels()).toHaveLength(0)
    })

    it('a confirmação da aba ativa some quando o agente encerra aqui', () => {
      setup()
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-7' }))
      expect(screen.getByText('Fechar o terminal e encerrar o agente?')).toBeInTheDocument()
      act(() => last!.onEnded?.())
      expect(screen.queryByText('Fechar o terminal e encerrar o agente?')).toBeNull()
    })

    it('o × da aba fica desligado enquanto o DELETE dela corre', async () => {
      let reply!: (r: Response) => void
      vi.stubGlobal('fetch', vi.fn((_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Promise<Response>((res) => { reply = res })
        : Promise.resolve(new Response('[]', { status: 200 })))))
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const x = screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' })
      fireEvent.click(x)
      await waitFor(() => expect(x).toBeDisabled())
      fireEvent.click(x)
      expect(dels()).toHaveLength(1)
      expect(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-7' })).toBeEnabled()
      await act(async () => { reply(new Response(null, { status: 204 })) })
      expect(props.onClosed).toHaveBeenCalledWith('t2')
      expect(x).toBeEnabled()
    })

    it('× de outra aba durante o DELETE não religa o × da primeira, e o fim dela ainda chega', async () => {
      let reply!: (r: Response) => void
      vi.stubGlobal('fetch', vi.fn((_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Promise<Response>((res) => { reply = res })
        : Promise.resolve(new Response('[]', { status: 200 })))))
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const x2 = screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' })
      fireEvent.click(x2)
      await waitFor(() => expect(x2).toBeDisabled())
      // × do t1 (vivo) remonta a confirmação para ele.
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-7' }))
      expect(screen.getByTestId('fechar-aba')).toHaveTextContent(/^Claude Code · NAC-7/)
      expect(x2).toBeDisabled()
      fireEvent.click(x2)
      expect(dels()).toHaveLength(1)
      await act(async () => { reply(new Response(null, { status: 204 })) })
      expect(props.onClosed).toHaveBeenCalledWith('t2')
      expect(x2).toBeEnabled()
      // A confirmação do t1 continua.
      expect(screen.getByTestId('fechar-aba')).toHaveTextContent(/^Claude Code · NAC-7/)
    })

    it('o rascunho de cada aba volta ao trocar de aba', () => {
      const { rerenderWith } = setup({ tabs: TWO(), active: 't1' })
      fireEvent.change(screen.getByLabelText('Enviar ao agente Claude Code'), { target: { value: 'rascunho do t1' } })
      rerenderWith({ tabs: TWO(), active: 't2' })
      expect(screen.getByLabelText('Enviar ao agente Claude Code')).toHaveValue('')
      rerenderWith({ tabs: TWO(), active: 't1' })
      expect(screen.getByLabelText('Enviar ao agente Claude Code')).toHaveValue('rascunho do t1')
    })

    it('cabeçalho e rótulo do diálogo usam o rótulo do ativo', () => {
      const tabs = [tab(term({ title: 'Tela de login' }), { label: 'Tela de login' }), tab(term({ id: 't2', card_key: 'NAC-8' }))]
      const { rerenderWith } = setup({ tabs, active: 't1' })
      const d = screen.getByRole('dialog', { name: 'Terminal Tela de login' })
      expect(within(d.querySelector('header')!).getByText('Tela de login')).toBeInTheDocument()
      rerenderWith({ tabs, active: 't2' })
      expect(screen.getByRole('dialog', { name: 'Terminal Claude Code · NAC-8' })).toBeInTheDocument()
      // Sem título do usuário o cabeçalho mostra só o agente: o card já vem no link ao lado.
      const header = d.querySelector('header')!
      expect(within(header).queryByText('Claude Code · NAC-8')).toBeNull()
      expect(within(header).getByText('Claude Code')).toBeInTheDocument()
      expect(within(header).getByRole('link', { name: 'NAC-8' })).toBeInTheDocument()
    })

    it('rótulo longo da aba corta com reticências e leva o rótulo inteiro no title', () => {
      const long = 'Um título bem comprido para a aba do terminal que não cabe'
      setup({ tabs: [tab(term({ title: long }), { label: long })], active: 't1' })
      const t = screen.getByRole('tab', { name: long })
      expect(t).toHaveAttribute('title', long)
      const text = within(t).getByText(long)
      expect(text.style.textOverflow).toBe('ellipsis')
      expect(text.style.overflow).toBe('hidden')
      expect(text.style.whiteSpace).toBe('nowrap')
      expect(text.style.maxWidth).not.toBe('')
    })

    it('depois de fechar uma aba que não é a ativa, o foco vai para a aba ativa', async () => {
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const x = screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' })
      x.focus()
      fireEvent.click(x)
      await waitFor(() => expect(props.onClosed).toHaveBeenCalledWith('t2'))
      expect(screen.getByRole('tab', { name: /NAC-7/ })).toHaveFocus()
    })

    it('erro do DELETE de uma aba continua visível depois de outro ×, e avisa para recarregar', async () => {
      let reply!: (r: Response) => void
      vi.stubGlobal('fetch', vi.fn((_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Promise<Response>((res) => { reply = res })
        : Promise.resolve(new Response('[]', { status: 200 })))))
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-7' }))
      await act(async () => { reply(new Response(JSON.stringify({ error: 'terminal não encontrado' }), { status: 404 })) })
      const alert = screen.getByRole('alert')
      expect(alert).toHaveTextContent('Claude Code · NAC-8')
      expect(alert).toHaveTextContent('terminal não encontrado')
      expect(props.onCloseFailed).toHaveBeenCalledWith('t2')
      expect(props.onClosed).not.toHaveBeenCalled()
      // A confirmação do t1 continua.
      expect(screen.getByTestId('fechar-aba')).toHaveTextContent(/^Claude Code · NAC-7/)
      // Nova tentativa no t2 tira o erro antigo.
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      expect(screen.queryByText(/terminal não encontrado/)).toBeNull()
    })

    it('fechar outra aba não tira o foco da confirmação aberta de uma terceira', async () => {
      let reply!: (r: Response) => void
      vi.stubGlobal('fetch', vi.fn((_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Promise<Response>((res) => { reply = res })
        : Promise.resolve(new Response('[]', { status: 200 })))))
      const tabs = [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED })), tab(term({ id: 't3', card_key: 'NAC-9' }))]
      const { props } = setup({ tabs, active: 't1' })
      // t2 (encerrado) fecha direto e fica esperando; o × do t3 (vivo) abre a confirmação.
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-9' }))
      const yes = screen.getByRole('button', { name: 'Sim, fechar' })
      yes.focus()
      await act(async () => { reply(new Response(null, { status: 204 })) })
      expect(props.onClosed).toHaveBeenCalledWith('t2')
      expect(yes).toHaveFocus()
    })

    it('fechar outra aba com o foco no corpo não mexe no foco', async () => {
      const { props } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const bar = screen.getByLabelText('Enviar ao agente Claude Code')
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      bar.focus()
      await waitFor(() => expect(props.onClosed).toHaveBeenCalledWith('t2'))
      expect(bar).toHaveFocus()
    })

    it('aba que some da lista (404) com o foco no × dela devolve o foco à aba ativa', async () => {
      vi.stubGlobal('fetch', vi.fn(async (_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Response(JSON.stringify({ error: 'terminal não encontrado' }), { status: 404 })
        : new Response('[]', { status: 200 }))))
      const { props, rerenderWith } = setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const x = screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' })
      x.focus()
      fireEvent.click(x)
      await waitFor(() => expect(props.onCloseFailed).toHaveBeenCalledWith('t2'))
      // A lista recarregada já não tem o t2.
      rerenderWith({ tabs: [tab(term())], active: 't1' })
      expect(x).not.toBeInTheDocument()
      expect(screen.getByRole('tab', { name: /NAC-7/ })).toHaveFocus()
    })

    it('aba que some da lista (404) com o foco na confirmação dela devolve o foco à aba ativa', async () => {
      vi.stubGlobal('fetch', vi.fn(async (_u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Response(JSON.stringify({ error: 'terminal não encontrado' }), { status: 404 })
        : new Response('[]', { status: 200 }))))
      const { props, rerenderWith } = setup({ tabs: TWO(), active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      const yes = screen.getByRole('button', { name: 'Sim, fechar' })
      yes.focus()
      fireEvent.click(yes)
      await waitFor(() => expect(props.onCloseFailed).toHaveBeenCalledWith('t2'))
      rerenderWith({ tabs: [tab(term())], active: 't1' })
      expect(yes).not.toBeInTheDocument()
      expect(screen.getByRole('tab', { name: /NAC-7/ })).toHaveFocus()
    })

    it('aba que some da lista não tira o foco de quem não estava nela', () => {
      const { rerenderWith } = setup({ tabs: TWO(), active: 't1' })
      const bar = screen.getByLabelText('Enviar ao agente Claude Code')
      bar.focus()
      rerenderWith({ tabs: [tab(term())], active: 't1' })
      expect(bar).toHaveFocus()
    })

    it('fechar com sucesso tira a linha de erro antiga de outra aba', async () => {
      vi.stubGlobal('fetch', vi.fn(async (u: string, i?: RequestInit) => (i?.method === 'DELETE' && u.includes('/t2')
        ? new Response(JSON.stringify({ error: 'daemon fora' }), { status: 502 })
        : new Response(i?.method === 'DELETE' ? null : '[]', { status: i?.method === 'DELETE' ? 204 : 200 }))))
      const tabs = [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED })), tab(term({ id: 't3', card_key: 'NAC-9', ...ENDED }))]
      const { props } = setup({ tabs, active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      expect(await screen.findByText(/daemon fora/)).toBeInTheDocument()
      // A ação seguinte (fechar o t3) dá certo: o erro do t2 não fica para trás.
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-9' }))
      await waitFor(() => expect(props.onClosed).toHaveBeenCalledWith('t3'))
      expect(screen.queryByText(/daemon fora/)).toBeNull()
      expect(screen.queryByRole('alert')).toBeNull()
    })

    it('sucesso de outro DELETE não apaga o erro de uma falha que chegou durante ele', async () => {
      const replies: Record<string, (r: Response) => void> = {}
      vi.stubGlobal('fetch', vi.fn((u: string, i?: RequestInit) => (i?.method === 'DELETE'
        ? new Promise<Response>((res) => { replies[u.includes('/t2') ? 't2' : 't3'] = res })
        : Promise.resolve(new Response('[]', { status: 200 })))))
      const tabs = [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED })), tab(term({ id: 't3', card_key: 'NAC-9', ...ENDED }))]
      const { props } = setup({ tabs, active: 't1' })
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-8' }))
      fireEvent.click(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-9' }))
      await act(async () => { replies.t2(new Response(JSON.stringify({ error: 'daemon fora' }), { status: 502 })) })
      expect(screen.getByText(/daemon fora/)).toBeInTheDocument()
      await act(async () => { replies.t3(new Response(null, { status: 204 })) })
      expect(props.onClosed).toHaveBeenCalledWith('t3')
      expect(screen.queryByText(/daemon fora/)).toBeInTheDocument()
    })

    describe('rolagem da faixa', () => {
      // Layout falso: cada aba tem 100 px, a faixa mostra 250 px.
      const props = ['offsetLeft', 'offsetWidth', 'clientWidth', 'scrollLeft'] as const
      const saved = new Map<string, PropertyDescriptor | undefined>()
      const scrolls = new WeakMap<Element, number>()
      const scrollIntoView = vi.fn()
      let origSIV: typeof Element.prototype.scrollIntoView
      const tabOf = (el: Element) => (el.hasAttribute('data-tab-id') ? Array.from(el.parentElement!.children).indexOf(el) : -1)
      beforeEach(() => {
        for (const k of props) saved.set(k, Object.getOwnPropertyDescriptor(HTMLElement.prototype, k))
        Object.defineProperty(HTMLElement.prototype, 'offsetLeft', { configurable: true, get() { const i = tabOf(this); return i < 0 ? 0 : i * 100 } })
        Object.defineProperty(HTMLElement.prototype, 'offsetWidth', { configurable: true, get() { return tabOf(this) < 0 ? 0 : 100 } })
        Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get() { return this.getAttribute('role') === 'tablist' ? 250 : 0 } })
        Object.defineProperty(HTMLElement.prototype, 'scrollLeft', { configurable: true, get() { return scrolls.get(this) ?? 0 }, set(v: number) { scrolls.set(this, v) } })
        origSIV = Element.prototype.scrollIntoView
        scrollIntoView.mockReset()
        Element.prototype.scrollIntoView = scrollIntoView
        return () => {
          for (const k of props) {
            const d = saved.get(k)
            if (d) Object.defineProperty(HTMLElement.prototype, k, d)
            else delete (HTMLElement.prototype as unknown as Record<string, unknown>)[k]
          }
          Element.prototype.scrollIntoView = origSIV
        }
      })
      const five = () => [1, 2, 3, 4, 5].map((n) => tab(term({ id: `t${n}`, card_key: `NAC-${n}` })))
      const stripEl = () => screen.getByRole('tablist', { name: 'Terminais' })

      it('a aba ativa entra na vista ao abrir e ao trocar, rolando só o necessário e só a faixa', () => {
        const { rerenderWith } = setup({ tabs: five(), active: 't4' })
        // t4 vai de 300 a 400: a faixa rola até a borda direita dela (com o ×).
        expect(stripEl().scrollLeft).toBe(150)
        expect(screen.getByRole('tab', { name: /NAC-4/ }).parentElement).toContainElement(screen.getByRole('button', { name: 'Fechar terminal Claude Code · NAC-4' }))
        rerenderWith({ tabs: five(), active: 't1' })
        expect(stripEl().scrollLeft).toBe(0)
        // t2 (100 a 200) já está na vista: nada muda.
        rerenderWith({ tabs: five(), active: 't2' })
        expect(stripEl().scrollLeft).toBe(0)
        expect(scrollIntoView).not.toHaveBeenCalled()
      })

      it('fechar abas depois da ativa não traz a faixa de volta', () => {
        const { rerenderWith } = setup({ tabs: five(), active: 't1' })
        // O usuário rola até o fim para fechar as abas distantes.
        stripEl().scrollLeft = 250
        rerenderWith({ tabs: five().filter((x) => x.t.id !== 't5'), active: 't1' })
        expect(stripEl().scrollLeft).toBe(250)
        rerenderWith({ tabs: five().filter((x) => x.t.id !== 't5' && x.t.id !== 't4'), active: 't1' })
        expect(stripEl().scrollLeft).toBe(250)
      })

      it('aba que sai antes da ativa e a tira da vista faz a faixa rolar até ela', () => {
        const { rerenderWith } = setup({ tabs: five(), active: 't5' })
        stripEl().scrollLeft = 0
        // Sem o t1, a t5 passa a 300–400, fora dos 0–250 visíveis.
        rerenderWith({ tabs: five().filter((x) => x.t.id !== 't1'), active: 't5' })
        expect(stripEl().scrollLeft).toBe(150)
      })
    })

    it('aba encerrada aparece em cinza com o estado', () => {
      setup({ tabs: [tab(term()), tab(term({ id: 't2', card_key: 'NAC-8', ...ENDED }))], active: 't1' })
      const ended = screen.getByRole('tab', { name: /NAC-8/ })
      expect(ended).toHaveAccessibleName('Claude Code · NAC-8 encerrado')
      expect(screen.getByRole('tab', { name: /NAC-7/ })).toHaveAccessibleName('Claude Code · NAC-7')
    })
  })

  describe('novos recursos do painel aberto', () => {
    it('painel de busca/peças começa recolhido e expande/recolhe pelo botão', () => {
      setup()
      expect(screen.queryByLabelText('Buscar peças')).toBeNull()
      const toggle = screen.getByRole('button', { name: /Buscar \/ Peças/ })
      expect(toggle).toHaveAttribute('aria-expanded', 'false')
      fireEvent.click(toggle)
      expect(screen.getByLabelText('Buscar peças')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: /Recolher busca/ })).toHaveAttribute('aria-expanded', 'true')
      fireEvent.click(screen.getByRole('button', { name: 'Recolher painel de busca' }))
      expect(screen.queryByLabelText('Buscar peças')).toBeNull()
    })

    it('botão + Novo terminal chama onCreateNew', () => {
      const onCreateNew = vi.fn()
      setup({ onCreateNew })
      fireEvent.click(screen.getByRole('button', { name: '+ Novo terminal' }))
      expect(onCreateNew).toHaveBeenCalledWith(false)
    })

    it('modo lado a lado abre 2 terminais simultâneos, troca lados e fecha a divisão', () => {
      const { props } = setup({ tabs: TWO(), active: 't1' })
      expect(screen.getByTestId('single-pane')).toBeInTheDocument()
      expect(life).toEqual(['mount t1'])

      fireEvent.click(screen.getByRole('button', { name: 'Lado a lado' }))
      expect(screen.getByTestId('split-panes')).toBeInTheDocument()
      expect(screen.getByTestId('pane-primary')).toBeInTheDocument()
      expect(screen.getByTestId('pane-secondary')).toBeInTheDocument()
      expect(life).toEqual(['mount t1', 'mount t2'])

      fireEvent.click(screen.getByRole('button', { name: 'Trocar lados' }))
      expect(props.onActivate).toHaveBeenCalledWith('t2')

      fireEvent.click(screen.getByRole('button', { name: 'Fechar divisão' }))
      expect(screen.getByTestId('single-pane')).toBeInTheDocument()
    })

    it('lado a lado com apenas 1 terminal oferece criar o segundo terminal', () => {
      const onCreateNew = vi.fn()
      setup({ onCreateNew })
      fireEvent.click(screen.getByRole('button', { name: 'Lado a lado' }))
      const createSecond = screen.getByRole('button', { name: '+ Criar segundo terminal' })
      fireEvent.click(createSecond)
      expect(onCreateNew).toHaveBeenCalledWith(true)
    })
  })
})
