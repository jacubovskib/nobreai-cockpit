import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Avatar, Badge, Button, EmptyState, Modal, Panel, Progress, Tabs, iniciais } from './ui'

describe('primitivas do visual novo', () => {
  it('Button: é type="button" por padrão e leva as classes de variante e tamanho', async () => {
    const onClick = vi.fn()
    render(<Button variant="primary" size="sm" onClick={onClick}>Salvar</Button>)
    const b = screen.getByRole('button', { name: 'Salvar' })
    expect(b).toHaveAttribute('type', 'button')
    expect(b).toHaveClass('team-btn', 'team-btn-primary', 'team-btn-sm')
    await userEvent.click(b)
    expect(onClick).toHaveBeenCalledTimes(1)
  })
  it('Badge: tom vira classe', () => {
    render(<Badge tone="warn">2 perguntas</Badge>)
    expect(screen.getByText('2 perguntas')).toHaveClass('team-badge', 'team-badge-warn')
  })
  it('Avatar: iniciais do nome e cor estável por id', () => {
    expect(iniciais('Ana Maria Lima')).toBe('AL')
    expect(iniciais('beto')).toBe('B')
    expect(iniciais('  ')).toBe('?')
    const { container, rerender } = render(<Avatar id={10} name="Ana Lima" />)
    const a = container.firstElementChild!
    expect(a).toHaveTextContent('AL')
    expect(a).toHaveClass('team-avatar-c2')
    expect(a).toHaveAttribute('aria-hidden', 'true')
    rerender(<Avatar id={10} name="Ana Lima" label="Responsável: Ana Lima" />)
    expect(screen.getByRole('img', { name: 'Responsável: Ana Lima' })).toHaveClass('team-avatar-c2')
  })
  it('Panel: com título vira região com cabeçalho', () => {
    render(<Panel title="Épicos" actions={<button type="button">Novo</button>}>conteúdo</Panel>)
    expect(screen.getByRole('heading', { level: 2, name: 'Épicos' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Novo' })).toBeInTheDocument()
  })
  it('Progress: expõe valor e limita ao máximo', () => {
    render(<Progress label="Entregue" value={12} max={8} />)
    const p = screen.getByRole('progressbar', { name: 'Entregue' })
    expect(p).toHaveAttribute('aria-valuenow', '8')
    expect(p).toHaveAttribute('aria-valuemax', '8')
    expect(p.firstElementChild).toHaveStyle({ width: '100%' })
  })
  it('EmptyState: título, texto e ação', () => {
    render(<EmptyState title="Nada no backlog" action={<button type="button">Criar</button>}>Crie a primeira história.</EmptyState>)
    expect(screen.getByText('Nada no backlog')).toBeInTheDocument()
    expect(screen.getByText('Crie a primeira história.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Criar' })).toBeInTheDocument()
  })

  function TabsDemo() {
    const [v, setV] = useState('geral')
    return (
      <Tabs label="Time" value={v} onChange={setV} tabs={[
        { id: 'geral', label: 'Geral', content: <p>painel geral</p> },
        { id: 'membros', label: 'Membros', content: <p>painel membros</p> },
        { id: 'projetos', label: 'Projetos', content: <p>painel projetos</p> },
      ]} />
    )
  }
  it('Tabs: papéis, aba marcada e painel ligado à aba', async () => {
    render(<TabsDemo />)
    expect(screen.getByRole('tablist', { name: 'Time' })).toBeInTheDocument()
    const geral = screen.getByRole('tab', { name: 'Geral' })
    expect(geral).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel', { name: 'Geral' })).toHaveTextContent('painel geral')
    await userEvent.click(screen.getByRole('tab', { name: 'Membros' }))
    expect(screen.getByRole('tab', { name: 'Membros' })).toHaveAttribute('aria-selected', 'true')
    expect(geral).toHaveAttribute('tabindex', '-1')
    expect(screen.getByRole('tabpanel', { name: 'Membros' })).toHaveTextContent('painel membros')
    expect(screen.queryByText('painel geral')).toBeNull()
  })
  it('Tabs: setas, Home e End trocam de aba e levam o foco', async () => {
    render(<TabsDemo />)
    screen.getByRole('tab', { name: 'Geral' }).focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(screen.getByRole('tab', { name: 'Membros' })).toHaveFocus()
    expect(screen.getByRole('tabpanel')).toHaveTextContent('painel membros')
    await userEvent.keyboard('{End}')
    expect(screen.getByRole('tab', { name: 'Projetos' })).toHaveFocus()
    await userEvent.keyboard('{ArrowRight}')
    expect(screen.getByRole('tab', { name: 'Geral' })).toHaveFocus()
    await userEvent.keyboard('{ArrowLeft}')
    expect(screen.getByRole('tab', { name: 'Projetos' })).toHaveAttribute('aria-selected', 'true')
    await userEvent.keyboard('{Home}')
    expect(screen.getByRole('tab', { name: 'Geral' })).toHaveAttribute('aria-selected', 'true')
  })

  function Campo({ nome }: { nome: string }) {
    const [t, setT] = useState('')
    return <input aria-label={nome} value={t} onChange={(e) => setT(e.target.value)} />
  }
  function TabsGuardaDemo() {
    const [v, setV] = useState('a')
    return (
      <Tabs keepMounted label="Guarda" value={v} onChange={setV} tabs={[
        { id: 'a', label: 'A', content: <Campo nome="Campo A" /> },
        { id: 'b', label: 'B', content: <Campo nome="Campo B" /> },
      ]} />
    )
  }
  it('Tabs keepMounted: a aba inativa fica montada e escondida, e guarda o que foi digitado', async () => {
    render(<TabsGuardaDemo />)
    await userEvent.type(screen.getByRole('textbox', { name: 'Campo A' }), 'rascunho')
    await userEvent.click(screen.getByRole('tab', { name: 'B' }))
    // Só o painel ativo está na árvore de acessibilidade; o outro continua no DOM, com hidden.
    expect(screen.getAllByRole('tabpanel')).toHaveLength(1)
    expect(screen.getByRole('tabpanel', { name: 'B' })).toBeVisible()
    expect(screen.queryByRole('textbox', { name: 'Campo A' })).toBeNull()
    expect(screen.getByLabelText('Campo A')).not.toBeVisible()
    expect(screen.getByLabelText('Campo A').closest('[role="tabpanel"]')).toHaveAttribute('hidden')
    await userEvent.click(screen.getByRole('tab', { name: 'A' }))
    expect(screen.getByRole('textbox', { name: 'Campo A' })).toHaveValue('rascunho')
  })

  function ModalDemo({ canClose = true }: { canClose?: boolean }) {
    const [open, setOpen] = useState(false)
    return (
      <>
        <button type="button" onClick={() => setOpen(true)}>Abrir</button>
        {open && (
          <Modal label="Confirmar" onClose={() => setOpen(false)} canClose={canClose}>
            <button type="button">Primeiro</button>
            <button type="button">Último</button>
          </Modal>
        )}
      </>
    )
  }
  it('Modal: foca o primeiro controle, prende o Tab e devolve o foco ao fechar com Esc', async () => {
    render(<ModalDemo />)
    await userEvent.click(screen.getByRole('button', { name: 'Abrir' }))
    const dlg = screen.getByRole('dialog', { name: 'Confirmar' })
    expect(dlg).toHaveAttribute('aria-modal', 'true')
    expect(screen.getByRole('button', { name: 'Primeiro' })).toHaveFocus()
    await userEvent.tab()
    expect(screen.getByRole('button', { name: 'Último' })).toHaveFocus()
    await userEvent.tab()
    expect(screen.getByRole('button', { name: 'Primeiro' })).toHaveFocus()
    await userEvent.tab({ shift: true })
    expect(screen.getByRole('button', { name: 'Último' })).toHaveFocus()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('button', { name: 'Abrir' })).toHaveFocus()
  })
  it('Modal: clique no fundo fecha; clique dentro não', async () => {
    const { container } = render(<ModalDemo />)
    await userEvent.click(screen.getByRole('button', { name: 'Abrir' }))
    await userEvent.click(screen.getByRole('dialog'))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    await userEvent.click(container.querySelector('.team-modal-backdrop')!)
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  it('Modal: canClose=false segura Esc e o clique no fundo', async () => {
    const { container } = render(<ModalDemo canClose={false} />)
    await userEvent.click(screen.getByRole('button', { name: 'Abrir' }))
    await userEvent.keyboard('{Escape}')
    await userEvent.click(container.querySelector('.team-modal-backdrop')!)
    expect(screen.getByRole('dialog', { name: 'Confirmar' })).toBeInTheDocument()
  })
  it('Modal: com texto não salvo dentro (data-unsaved), Esc e o clique no fundo não fecham', async () => {
    function Demo() {
      const [open, setOpen] = useState(true)
      const [t, setT] = useState('')
      return open ? (
        <Modal label="Rascunho" onClose={() => setOpen(false)}>
          <textarea aria-label="Texto" value={t} data-unsaved={t !== '' || undefined} onChange={(e) => setT(e.target.value)} />
        </Modal>
      ) : null
    }
    const { container } = render(<Demo />)
    const txt = screen.getByRole('textbox', { name: 'Texto' })
    await userEvent.type(txt, 'não perder')
    await userEvent.keyboard('{Escape}')
    await userEvent.click(container.querySelector('.team-modal-backdrop')!)
    expect(screen.getByRole('textbox', { name: 'Texto' })).toHaveValue('não perder')
    await userEvent.clear(txt)
    await userEvent.click(container.querySelector('.team-modal-backdrop')!)
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
