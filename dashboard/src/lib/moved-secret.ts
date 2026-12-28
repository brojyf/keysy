import { createContext } from 'react'

export type MovedSecret = { id: number; organizationID: string; key: string; from: string; to: string; status: 'moved' | 'undoing' | 'undone' | 'failed' }

export type MovedSecretBar = {
  move: MovedSecret | null
  show: (key: string, from: string, to: string) => void
  undo: () => void
  setHovered: (hovered: boolean) => void
  setFocused: (focused: boolean) => void
}

export const MovedSecretContext = createContext<MovedSecretBar | null>(null)

export function movedSecretParts({ key, from, to, status }: MovedSecret) {
  if (status === 'failed') return { before: 'Could not undo the move', key: '', after: '' }
  return { before: 'Moved ', key, after: status === 'undone' ? ` back to ${from}` : ` to ${to}` }
}

export function movedSecretText(move: MovedSecret) {
  const { before, key, after } = movedSecretParts(move)
  return before + key + after
}
