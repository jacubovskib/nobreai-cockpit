// Onde o "Continuar" abre o agente: no terminal da plataforma (background) ou
// numa janela do terminal do sistema (terminal). A escolha fica no navegador;
// sem escolha salva vale o modo padrão da Configuração.
export type LaunchChoice = 'background' | 'terminal'

const KEY = 'nobre.launchChoice'

export function getLaunchChoice(settingsMode?: string): LaunchChoice {
  try {
    const v = localStorage.getItem(KEY)
    if (v === 'background' || v === 'terminal') return v
  } catch { /* sem localStorage: cai no padrão */ }
  return settingsMode === 'background' ? 'background' : 'terminal'
}

export function setLaunchChoice(m: LaunchChoice): void {
  try { localStorage.setItem(KEY, m) } catch { /* ignora */ }
}
