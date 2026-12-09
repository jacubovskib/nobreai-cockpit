import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Settings } from '../../api/types'
import { bodies, mockApi, reply } from '../knowledge/testutil'

const unlock = vi.fn()
const play = vi.fn(() => true)
let unlocked = false
vi.mock('../../sound/terminalSound', () => ({
  soundEngine: { unlock: () => unlock(), play: (...a: unknown[]) => (play as (...x: unknown[]) => boolean)(...a), isUnlocked: () => unlocked, subscribe: () => () => {} },
  useSoundUnlocked: () => unlocked,
}))

import { TerminalSoundSettings } from './TerminalSoundSettings'

const puts = (fn: ReturnType<typeof mockApi>) => bodies(fn, 'PUT', '/api/settings')

function show(s: Partial<Settings>) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><TerminalSoundSettings settings={s as Settings} /></QueryClientProvider>)
}

beforeEach(() => { unlocked = false; unlock.mockClear(); play.mockClear() })
afterEach(() => vi.unstubAllGlobals())

const saved: Partial<Settings> = { rules: { goal: true }, terminal_sound: true, terminal_sound_volume: 60, terminal_sound_working: false, terminal_sound_waiting: true, terminal_sound_done: true }

describe('TerminalSoundSettings', () => {
  it('mostra o interruptor geral, o volume e os três estados (implementando desligado por padrão)', () => {
    mockApi({})
    show({ rules: {} }) // daemon sem os campos: padrões
    expect(screen.getByRole('checkbox', { name: 'Tocar som nos terminais' })).toBeChecked()
    expect(screen.getByRole('slider', { name: 'Volume' })).toHaveValue('60')
    expect(screen.getByRole('checkbox', { name: 'Implementando' })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Aguardando você' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Concluído' })).toBeChecked()
    for (const n of ['Implementando', 'Aguardando você', 'Concluído']) {
      expect(screen.getByRole('button', { name: `Testar o som de ${n}` })).toBeInTheDocument()
    }
  })

  it('Testar libera o áudio (o clique é o gesto) e toca o estado com o volume atual', () => {
    mockApi({})
    show(saved)
    fireEvent.change(screen.getByRole('slider', { name: 'Volume' }), { target: { value: '80' } })
    fireEvent.click(screen.getByRole('button', { name: 'Testar o som de Aguardando você' }))
    expect(unlock).toHaveBeenCalledTimes(1)
    expect(play).toHaveBeenCalledWith('aguardando', 80)
    expect(unlock.mock.invocationCallOrder[0]).toBeLessThan(play.mock.invocationCallOrder[0])
  })

  it('bloqueado mostra o aviso para clicar na página; destravado, some', () => {
    mockApi({})
    const a = show(saved)
    expect(screen.getByRole('status')).toHaveTextContent('Clique na página para liberar o som')
    a.unmount()
    unlocked = true
    show(saved)
    expect(screen.queryByText(/Clique na página para liberar o som/)).toBeNull()
  })

  it('salvar manda o mapa completo de regras e os cinco campos', async () => {
    const fn = mockApi({ 'PUT /api/settings': saved })
    show(saved)
    fireEvent.click(screen.getByRole('checkbox', { name: 'Implementando' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Concluído' }))
    fireEvent.change(screen.getByRole('slider', { name: 'Volume' }), { target: { value: '25' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar terminais e som' }))
    await waitFor(() => expect(puts(fn)).toHaveLength(1))
    expect(puts(fn)[0]).toEqual({
      rules: { goal: true }, terminal_sound: true, terminal_sound_volume: 25,
      terminal_sound_working: true, terminal_sound_waiting: true, terminal_sound_done: false,
    })
    expect(await screen.findByText('Salvo.')).toBeInTheDocument()
  })

  it('o 400 do daemon aparece na linha de erro', async () => {
    mockApi({ 'PUT /api/settings': reply(400, { error: 'terminal_sound_volume deve ficar entre 0 e 100' }) })
    show(saved)
    fireEvent.click(screen.getByRole('button', { name: 'Salvar terminais e som' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('terminal_sound_volume deve ficar entre 0 e 100')
  })
})
