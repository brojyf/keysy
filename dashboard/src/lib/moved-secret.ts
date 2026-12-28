import { createContext } from 'react'

export type MovedSecret = { id: number; organizationID: string; key: string; from: string; to: string } & (
  { status: 'moved' | 'undoing' | 'undone' } | { status: 'failed'; message: string; requestId?: string | null }
)

export type MovedSecretBar = {
  move: MovedSecret | null
  show: (key: string, from: string, to: string) => void
  undo: () => void
  close: () => void
  setHovered: (hovered: boolean) => void
  setFocused: (focused: boolean) => void
}

export const MovedSecretContext = createContext<MovedSecretBar | null>(null)

export function movedSecretParts(move: MovedSecret) {
  if (move.status === 'failed') return { before: move.message, key: '', after: '' }
  const { key, from, to, status } = move
  return { before: 'Moved ', key, after: status === 'undone' ? ` back to ${from}` : ` to ${to}` }
}

export function movedSecretText(move: MovedSecret) {
  const { before, key, after } = movedSecretParts(move)
  if (move.status === 'failed' && move.requestId) return `${before}. Request ID ${move.requestId}`
  return before + key + after
}
