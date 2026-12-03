import { useSyncExternalStore } from 'react'

// O pacote do Second Brain: os blocos escolhidos (Curadoria, Pergunte) e o
// nome, em memória, como os rascunhos de inputDrafts.ts. Vive até recarregar
// a página. O estado é um objeto só, trocado a cada mudança: usePack
// (useSyncExternalStore) compara a referência.
export interface Pack {
  name: string
  ids: number[]
}

const DEFAULT_NAME = 'Pacote'
const EMPTY: Pack = { name: DEFAULT_NAME, ids: [] }

let pack: Pack = EMPTY
const listeners = new Set<() => void>()

function set(next: Pack): void {
  pack = next
  listeners.forEach((f) => f())
}

export const packName = (): string => pack.name
export const packIds = (): number[] => pack.ids

export function setPackName(n: string): void {
  if (n !== pack.name) set({ ...pack, name: n })
}

// addToPack põe os ids que ainda não estão, na ordem em que chegaram.
export function addToPack(ids: number[]): void {
  const next = [...pack.ids]
  for (const id of ids) if (!next.includes(id)) next.push(id)
  if (next.length !== pack.ids.length) set({ ...pack, ids: next })
}

export function removeFromPack(id: number): void {
  if (pack.ids.includes(id)) set({ ...pack, ids: pack.ids.filter((x) => x !== id) })
}

export function clearPack(): void {
  if (pack.ids.length > 0) set({ ...pack, ids: [] })
}

export function subscribePack(f: () => void): () => void {
  listeners.add(f)
  return () => { listeners.delete(f) }
}

// Só para os testes: volta ao pacote vazio, com o nome padrão.
export function resetPack(): void {
  set(EMPTY)
}

export const usePack = (): Pack => useSyncExternalStore(subscribePack, () => pack)
