import { useSyncExternalStore } from 'react'

export type CaptureTab = 'drop' | 'paste' | 'create'

export interface CaptureState {
  open: boolean
  tab: CaptureTab
  projectId: number | null
  linkToDocId: number | null
  linkToDocTitle: string
  packOpen: boolean
}

let state: CaptureState = {
  open: false,
  tab: 'drop',
  projectId: null,
  linkToDocId: null,
  linkToDocTitle: '',
  packOpen: false,
}

const listeners = new Set<() => void>()
const emit = () => listeners.forEach((fn) => fn())

export function openCapture(opts: { tab?: CaptureTab; projectId?: number | null; linkToDocId?: number | null; linkToDocTitle?: string } = {}) {
  state = {
    ...state,
    open: true,
    tab: opts.tab ?? 'drop',
    projectId: opts.projectId ?? null,
    linkToDocId: opts.linkToDocId ?? null,
    linkToDocTitle: opts.linkToDocTitle ?? '',
  }
  emit()
}

export function closeCapture() {
  if (!state.open) return
  state = { ...state, open: false, linkToDocId: null, linkToDocTitle: '' }
  emit()
}

export function setCaptureTab(tab: CaptureTab) {
  state = { ...state, tab }
  emit()
}

export function openPackDrawer() {
  state = { ...state, packOpen: true }
  emit()
}

export function closePackDrawer() {
  if (!state.packOpen) return
  state = { ...state, packOpen: false }
  emit()
}

export function useCaptureState(): CaptureState {
  return useSyncExternalStore(
    (cb) => {
      listeners.add(cb)
      return () => listeners.delete(cb)
    },
    () => state,
  )
}
