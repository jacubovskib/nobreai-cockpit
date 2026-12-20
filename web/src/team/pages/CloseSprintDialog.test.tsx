import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { CloseSprintDialog } from './CloseSprintDialog'
import { mockFetch, sprintBoardFixture, wrap } from '../testutil'
import type { SprintBoardItem } from '../types'

afterEach(() => vi.unstubAllGlobals())

const [p1, p2, p3] = sprintBoardFixture.items
const p4: SprintBoardItem = { ...p3, key: 'PRD-4', title: 'Trocar e-mail' }

// O board muda com o diálogo aberto: o botão troca os itens que o diálogo recebe.
function Harness({ antes, depois }: { antes: SprintBoardItem[]; depois: SprintBoardItem[] }) {
  const [items, setItems] = useState(antes)
  return (
    <>
      <button type="button" onClick={() => setItems(depois)}>board mudou</button>
      <CloseSprintDialog sprint={sprintBoardFixture.sprint} items={items} onClose={() => {}} />
    </>
  )
}

describe('CloseSprintDialog', () => {
  it('o mapa sai dos itens abertos na hora de encerrar', async () => {
    let enviado: unknown
    mockFetch({
      'POST /api/sprints/1/close': (init: RequestInit | undefined) => {
        enviado = JSON.parse(String(init?.body))
        return { body: { closed: sprintBoardFixture.sprint, next: sprintBoardFixture.sprint } }
      },
    })
    // Antes: PRD-2 e PRD-3 abertos. Depois: PRD-2 foi aceito, PRD-4 entrou.
    wrap(<Harness antes={[p1, p2, p3]} depois={[p1, { ...p2, state: 'concluido' }, p3, p4]} />)
    const dlg = screen.getByRole('dialog', { name: 'Encerrar Sprint 1' })
    await userEvent.selectOptions(within(dlg).getByRole('combobox', { name: 'Destino de PRD-3' }), 'backlog')
    await userEvent.selectOptions(within(dlg).getByRole('combobox', { name: 'Destino de PRD-2' }), 'backlog')
    await userEvent.click(screen.getByRole('button', { name: 'board mudou' }))

    expect(within(dlg).queryByRole('combobox', { name: 'Destino de PRD-2' })).toBeNull()
    expect(within(dlg).getByRole('combobox', { name: 'Destino de PRD-4' })).toHaveValue('next')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Encerrar' }))
    await waitFor(() => expect(enviado).toEqual({ items: { 'PRD-3': 'backlog', 'PRD-4': 'next' } }))
  })

  it('o foco começa em Cancelar e Esc fecha', async () => {
    mockFetch({})
    const onClose = vi.fn()
    wrap(<CloseSprintDialog sprint={sprintBoardFixture.sprint} items={[p1, p2, p3]} onClose={onClose} />)
    const dlg = screen.getByRole('dialog', { name: 'Encerrar Sprint 1' })
    expect(within(dlg).getByRole('button', { name: 'Cancelar' })).toHaveFocus()
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
