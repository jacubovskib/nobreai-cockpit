// Registro das barras de entrada dos tiles: a paleta (Ctrl+K) e a lista do #
// falam com a barra do terminal focado por aqui, sem passar por props.
import { useSyncExternalStore } from 'react'

export interface TileInputHandle {
  insert(piece: string): void // insere na posição do cursor e foca a barra
  pickPrompt(slug: string): void // mesmo efeito de escolher na lista do #
  focus(): void
  getText?(): string // texto atual digitado na barra (ex.: pré-preencher "Salvar prompt")
}

const handles = new Map<string, TileInputHandle>()
const subs = new Set<() => void>()
const notify = () => subs.forEach((f) => f())

// Devolve o cancelamento: só apaga se o registrado ainda for o mesmo handle.
export function registerInput(terminalId: string, h: TileInputHandle): () => void {
  handles.set(terminalId, h)
  notify()
  return () => {
    if (handles.get(terminalId) === h) { handles.delete(terminalId); notify() }
  }
}

export function inputFor(terminalId: string | null): TileInputHandle | null {
  return terminalId === null ? null : (handles.get(terminalId) ?? null)
}

const subscribe = (f: () => void) => { subs.add(f); return () => { subs.delete(f) } }

// Verdadeiro enquanto há barra registrada para o terminal (a coluna de peças
// liga e desliga os itens por aqui).
export function useInputReady(terminalId: string): boolean {
  return useSyncExternalStore(subscribe, () => handles.has(terminalId))
}
