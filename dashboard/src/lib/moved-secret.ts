import { createContext } from 'react'

export type MovedSecret = { id: number; organizationID: string; keys: string[]; from: string; to: string } & (
  { status: 'moved' | 'undoing' | 'undone' } | { status: 'failed'; message: string; requestId?: string | null }
)

export type MovedSecretBar = {
  move: MovedSecret | null
  show: (keys: string[], from: string, to: string) => void
  undo: () => void
  close: () => void
  setHovered: (hovered: boolean) => void
  setFocused: (focused: boolean) => void
}

export const MovedSecretContext = createContext<MovedSecretBar | null>(null)

export function movedSecretLabel(keys: string[]) {
  return keys.length > 1 ? `${keys.length} secrets` : keys[0]
}

export function movedSecretParts(move: MovedSecret) {
  if (move.status === 'failed') return { before: move.message, key: '', after: '' }
  const { keys, from, to, status } = move
  return { before: 'Moved ', key: movedSecretLabel(keys), after: status === 'undone' ? ` back to ${from}` : ` to ${to}` }
}

export function movedSecretText(move: MovedSecret) {
  const { before, key, after } = movedSecretParts(move)
  if (move.status === 'failed' && move.requestId) return `${before}. Request ID ${move.requestId}`
  return before + key + after
}
