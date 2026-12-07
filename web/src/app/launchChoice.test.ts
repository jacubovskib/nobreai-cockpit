import { getLaunchChoice, setLaunchChoice } from './launchChoice'

afterEach(() => localStorage.clear())

describe('launchChoice', () => {
  it('sem escolha salva segue a Configuração, com terminal como padrão', () => {
    expect(getLaunchChoice('background')).toBe('background')
    expect(getLaunchChoice('terminal')).toBe('terminal')
    expect(getLaunchChoice('tmux')).toBe('terminal')
    expect(getLaunchChoice()).toBe('terminal')
  })
  it('a escolha salva vale mais que a Configuração', () => {
    setLaunchChoice('background')
    expect(getLaunchChoice('terminal')).toBe('background')
    setLaunchChoice('terminal')
    expect(getLaunchChoice('background')).toBe('terminal')
  })
})
