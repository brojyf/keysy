import { useQuery } from '@tanstack/react-query'
import { Check, ChevronRight, Folder } from 'lucide-react'
import { useContext, useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { TableSearch } from './account-table-controls'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import RequestID from './request-id'
import { closeDialog, openDialog } from '../lib/dialog-controls'
import { completePath, moveTargets } from '../lib/folder-tree'
import { MovedSecretContext, movedSecretLabel } from '../lib/moved-secret'
import { RequestError } from '../lib/request-error'
import { secretFolderQueryOptions } from '../lib/secret-queries'
import { useMoveSecret } from '../lib/use-move-secret'
import './move-secret-dialog.css'

export default function MoveSecretDialog({ secretKeys, folder, onClose, onMoved }: { secretKeys: string[]; folder: string; onClose: () => void; onMoved: () => void }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const folders = useQuery({ ...secretFolderQueryOptions(user.id, organization!.id, organization!.role, onSignedOut), enabled: false }).data ?? []
  const moveSecret = useMoveSecret()
  const movedBar = useContext(MovedSecretContext)
  const dialog = useRef<HTMLDialogElement>(null)
  const list = useRef<HTMLUListElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const listID = useId()
  const [query, setQuery] = useState('')
  const [picked, setPicked] = useState('')
  const [active, setActive] = useState(-1)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<{ message: string; requestId?: string | null } | null>(null)
  const paths = folders.map((item) => item.folder)
  const targets = moveTargets(paths, folder, query)
  const taken = folders.find((item) => item.folder === picked)?.keys ?? []
  const clashing = pending ? [] : secretKeys.filter((key) => taken.includes(key))
  const clash = clashing.length > 0
  const movable = !!picked && !pending && !clash

  const input = () => dialog.current!.querySelector('input')!

  useEffect(() => {
    openDialog(dialog.current!)
    input().focus()
  }, [])

  function search(value: string) {
    setQuery(value)
    setPicked(completePath(paths, folder, value))
    setActive(-1)
    setError(null)
    box.current!.scrollTop = 0
  }

  function slide(direction: 1 | -1) {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
    list.current!.animate?.([{ opacity: 0, transform: `translateX(${6 * direction}px)` }, { opacity: 1, transform: 'none' }], { duration: 140, easing: 'ease-out' })
  }

  function choose(index: number) {
    const target = targets[index]
    if (!target || target.current || pending) return
    if (target.hasSubfolders) {
      slide(1)
      search(`${target.path}/`)
      input().focus()
      return
    }
    setPicked(target.path)
    setActive(index)
    setError(null)
  }

  async function move() {
    if (!movable) return
    const element = dialog.current!
    setPending(true)
    setError(null)
    try {
      const result = await moveSecret(secretKeys, folder, picked)
      if (result === 'signed-out') return
      if (result === 'moved') {
        await closeDialog(element)
        movedBar?.show(secretKeys, folder, picked)
        onMoved()
        return
      }
      setError(result)
    } catch (failure) {
      setError(failure instanceof RequestError ? { message: `Couldn't move the ${secretKeys.length > 1 ? 'secrets' : 'secret'}. Try again.`, requestId: failure.requestId } : { message: "Couldn't reach Keysy" })
    }
    setPending(false)
  }

  function keyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing) return
    if (event.key === 'Enter') {
      event.preventDefault()
      if (targets[active] && targets[active].path !== picked) choose(active)
      else void move()
      return
    }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    event.preventDefault()
    const step = event.key === 'ArrowDown' ? 1 : -1
    let next = active
    for (let tried = 0; tried < targets.length; tried++) {
      next = next < 0 && step < 0 ? targets.length - 1 : (next + step + targets.length) % targets.length
      if (!targets[next].current) {
        setActive(next)
        document.getElementById(`${listID}-${next}`)?.scrollIntoView?.({ block: 'nearest' })
        return
      }
    }
  }

  return (
    <Dialog ref={dialog} title={`Move ${movedSecretLabel(secretKeys)}`} closable={!pending} onClose={onClose}
      action={<Button variant="primary" disabled={!movable} onClick={() => void move()}>Move</Button>}>
      <div className="move-search">
        <TableSearch label="Search folders or type a path" value={query} onChange={search} onClear={() => { if (query.includes('/')) slide(-1) }} inputProps={{
          role: 'combobox', 'aria-expanded': true, 'aria-controls': listID, 'aria-autocomplete': 'list',
          'aria-activedescendant': targets[active] ? `${listID}-${active}` : undefined,
          autoComplete: 'off', autoCapitalize: 'none', spellCheck: false, onKeyDown: keyDown,
        }} />
      </div>
      <div ref={box} className="move-targets">
        <ul ref={list} id={listID} role="listbox" aria-label="Folders" hidden={!targets.length} onMouseDown={(event) => event.preventDefault()}>
          {targets.map((target, index) => (
            <li key={target.path} id={`${listID}-${index}`} role="option" aria-selected={target.path === picked} aria-disabled={target.current} className={index === active ? 'move-target-active' : undefined} onClick={() => choose(index)}>
              <Folder size={14} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
              <span>{target.path}</span>
              {target.current ? 'Current folder'
                : target.hasSubfolders ? <ChevronRight className="move-target-open" size={14} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
                : target.path === picked && <Check size={14} strokeWidth={2.5} absoluteStrokeWidth aria-hidden />}
            </li>
          ))}
        </ul>
        {!targets.length && <p className="move-targets-empty" role="status">No folders match “{query.trim()}”</p>}
      </div>
      <div className="move-message" role="alert">
        {clash ? <p className="dialog-error">{picked} already has {clashing.slice(0, 3).join(', ')}{clashing.length > 3 && `, and ${clashing.length - 3} more`}.</p> : error && <p className="dialog-error">{error.message}</p>}
        {!clash && error?.requestId && <RequestID requestId={error.requestId} />}
      </div>
    </Dialog>
  )
}
