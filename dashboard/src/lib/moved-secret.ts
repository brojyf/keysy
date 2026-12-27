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

export function movedSecretText({ key, from, to, status }: MovedSecret) {
  if (status === 'failed') return 'Could not undo the move'
  return status === 'undone' ? `Moved ${key} back to ${from}` : `Moved ${key} to ${to}`
}
