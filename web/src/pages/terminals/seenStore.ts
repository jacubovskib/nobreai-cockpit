// Persistência do "já vi" de cada terminal no navegador (localStorage): o
// selo "Terminou" some quando o terminal é aberto e não volta ao recarregar a
// página. Tolerante a dados velhos ou corrompidos.
export const SEEN_KEY = 'nobre.terminais.vistos.v1'

export type SeenMap = Record<string, number>

export function loadSeen(s?: Pick<Storage, 'getItem'>): SeenMap {
  const out: SeenMap = {}
  try {
    const raw = (s ?? window.localStorage).getItem(SEEN_KEY)
    const v: unknown = raw ? JSON.parse(raw) : null
    if (typeof v !== 'object' || v === null || Array.isArray(v)) return out
    for (const [id, at] of Object.entries(v)) {
      if (typeof at === 'number' && Number.isFinite(at) && at > 0) out[id] = at
    }
  } catch {
    // Sem armazenamento ou JSON inválido: começa vazio.
  }
  return out
}

// saveSeen grava só os terminais de keep (os que ainda existem), para a lista não crescer.
export function saveSeen(seen: SeenMap, keep?: Iterable<string>, s?: Pick<Storage, 'setItem'>): void {
  let out = seen
  if (keep) {
    const ids = new Set(keep)
    out = Object.fromEntries(Object.entries(seen).filter(([id]) => ids.has(id)))
  }
  try {
    ;(s ?? window.localStorage).setItem(SEEN_KEY, JSON.stringify(out))
  } catch {
    // Sem armazenamento (modo privado, cota cheia): o "já vi" só não persiste.
  }
}
