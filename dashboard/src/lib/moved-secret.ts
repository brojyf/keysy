import { createContext } from 'react'

export type MovedSecret = { id: number; organizationID: string; keys: string[]; from: string; to: string; status: 'moved' | 'undoing' | 'undone' | 'failed' }

export type MovedSecretBar = {
  move: MovedSecret | null
  show: (keys: string[], from: string, to: string) => void
  undo: () => void
  setHovered: (hovered: boolean) => void
  setFocused: (focused: boolean) => void
}

export const MovedSecretContext = createContext<MovedSecretBar | null>(null)

export function movedSecretText({ keys, from, to, status }: MovedSecret) {
  if (status === 'failed') return 'Could not undo the move'
  const moved = keys.length > 1 ? `${keys.length} secrets` : keys[0]
  return status === 'undone' ? `Moved ${moved} back to ${from}` : `Moved ${moved} to ${to}`
}
