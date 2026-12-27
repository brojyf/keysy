import { CircleAlert } from 'lucide-react'
import { useEffect } from 'react'
import Button from './button'
import type { MovedSecretBar } from '../lib/moved-secret'

export default function MovedBar({ bar: { move, undo, setHovered, setFocused } }: { bar: MovedSecretBar }) {
  useEffect(() => () => { setHovered(false); setFocused(false) }, [setHovered, setFocused])
  if (!move) return null
  const { keys, from, to, status } = move
  return (
    <div className="account-save-bar secret-moved-bar" onPointerEnter={() => setHovered(true)} onPointerLeave={() => setHovered(false)} onFocus={() => setFocused(true)} onBlur={() => setFocused(false)}>
      {status === 'failed'
        ? <span className="account-save-error"><CircleAlert size={16} aria-hidden />Could not undo the move</span>
        : <span>Moved {keys.length > 1 ? `${keys.length} secrets` : <code className="confirm-phrase">{keys[0]}</code>} {status === 'undone' ? `back to ${from}` : `to ${to}`}</span>}
      {(status === 'moved' || status === 'undoing') && <Button disabled={status === 'undoing'} onClick={undo}>Undo</Button>}
    </div>
  )
}
