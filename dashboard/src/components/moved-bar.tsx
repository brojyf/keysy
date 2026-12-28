import { CircleAlert, X } from 'lucide-react'
import { useEffect } from 'react'
import Button from './button'
import IconButton from './icon-button'
import RequestID from './request-id'
import { movedSecretParts, type MovedSecretBar } from '../lib/moved-secret'

export default function MovedBar({ bar: { move, undo, close, setHovered, setFocused }, undoDisabled }: { bar: MovedSecretBar; undoDisabled: boolean }) {
  useEffect(() => () => { setHovered(false); setFocused(false) }, [setHovered, setFocused])
  if (!move) return null
  const { status } = move
  const { before, key, after } = movedSecretParts(move)
  return (
    <div className="account-save-bar secret-moved-bar" onPointerEnter={() => setHovered(true)} onPointerLeave={() => setHovered(false)} onFocus={(event) => setFocused(event.target.matches(':focus-visible'))} onBlur={() => setFocused(false)}>
      {status === 'failed'
        ? <span className="account-save-error"><CircleAlert size={16} aria-hidden />{before}</span>
        : <span>{before}{move.keys.length > 1 ? key : <code className="confirm-phrase">{key}</code>}{after}</span>}
      {status === 'failed' && move.requestId && <RequestID requestId={move.requestId} />}
      {(status === 'moved' || status === 'undoing') && <Button disabled={status === 'undoing' || undoDisabled} onClick={undo}>Undo</Button>}
      {status === 'failed' && <IconButton shape="square" aria-label="Close" onClick={close}><X size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden /></IconButton>}
    </div>
  )
}
