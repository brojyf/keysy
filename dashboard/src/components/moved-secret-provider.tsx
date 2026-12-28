import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useCurrentUser } from './current-user'
import { MovedSecretContext, movedSecretText, type MovedSecret } from '../lib/moved-secret'
import { RequestError } from '../lib/request-error'
import { useMoveSecret } from '../lib/use-move-secret'

const visibleMs = 10_000

export default function MovedSecretProvider({ children }: { children: ReactNode }) {
  const organizationID = useCurrentUser().organization?.id ?? ''
  const moveSecret = useMoveSecret()
  const [move, setMove] = useState<MovedSecret | null>(null)
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const lastID = useRef(0)
  if (move && move.organizationID !== organizationID) setMove(null)

  useEffect(() => {
    if (!move || move.status === 'undoing' || move.status === 'failed' || hovered || focused) return
    const timer = setTimeout(() => setMove(null), visibleMs)
    return () => clearTimeout(timer)
  }, [move, hovered, focused])

  const moveID = move?.id
  useEffect(() => {
    if (moveID) document.querySelector<HTMLButtonElement>('.secret-moved-bar button')?.focus()
  }, [moveID])

  function show(keys: string[], from: string, to: string) {
    setFocused(false)
    setMove({ id: ++lastID.current, organizationID, keys, from, to, status: 'moved' })
  }

  async function undo() {
    if (move?.status !== 'moved') return
    setMove({ ...move, status: 'undoing' })
    let next: MovedSecret | null
    try {
      const result = await moveSecret(move.keys, move.to, move.from)
      if (result === 'signed-out') next = null
      else if (result === 'moved') next = { ...move, status: 'undone' }
      else next = { ...move, status: 'failed', message: `Could not undo the move. ${result.message}` }
    } catch (failure) {
      next = failure instanceof RequestError
        ? { ...move, status: 'failed', message: 'Could not undo the move', requestId: failure.requestId }
        : { ...move, status: 'failed', message: "Couldn't reach Keysy" }
    }
    setMove((latest) => latest?.id === move.id ? next : latest)
    setFocused(false)
    if (next?.status === 'undone') window.requestAnimationFrame(() => {
      if (document.activeElement === document.body) document.querySelector<HTMLButtonElement>(`button[aria-label="More actions for ${move.keys[0]}"]`)?.focus()
    })
  }

  return (
    <MovedSecretContext.Provider value={{ move, show, undo: () => void undo(), close: () => setMove(null), setHovered, setFocused }}>
      {children}
      <span className="visually-hidden moved-secret-announcement" role="status">{move && move.status !== 'undoing' ? movedSecretText(move) : ''}</span>
    </MovedSecretContext.Provider>
  )
}
