import { useQueryClient } from '@tanstack/react-query'
import { useBlocker, useNavigate, useRouter } from '@tanstack/react-router'
import { Check, Copy, KeyRound, Undo2, X } from 'lucide-react'
import { useContext, useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode, type Ref, type RefObject, type SetStateAction } from 'react'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import IconButton from './icon-button'
import MoveSecretDialog from './move-secret-dialog'
import MovedBar from './moved-bar'
import SaveBar from './save-bar'
import SaveFailedDialog from './save-failed-dialog'
import { Expiry, NoteInput, NoteToggle } from './secret-metadata'
import SecretRowMenu from './secret-row-menu'
import { openDialog } from '../lib/dialog-controls'
import { useKeyboardShortcuts, useShiftShortcut } from '../lib/keyboard-shortcuts'
import { MovedSecretContext } from '../lib/moved-secret'
import { providerIcon } from '../lib/provider-icons'
import { RequestError } from '../lib/request-error'
import { useSecretIcons } from '../lib/secret-icons'
import { applyChanges, draftIssue, folderIssue, isChanged, toChanges, type SecretChange, type SecretDraft } from '../lib/secret-drafts'
import { readSecretValue, saveSecrets, secretFolderQueryOptions, type SecretDetail, type SecretFolder } from '../lib/secret-queries'
import { useSaveBar } from '../lib/use-save-bar'
import { useSecretSelection } from '../lib/use-secret-selection'
import { organizationPath } from '../lib/organization-route'

type Reading = { key: string; status: 'loading' | 'failed' }

let nextDraft = 0
const newDraft = (): SecretDraft => ({ id: `new-${nextDraft++}`, key: '', value: '' })

export default function SecretTable({ folder, keys, details, header, pathFolders, empty, children }: { folder: string; keys: string[]; details?: Record<string, SecretDetail>; header: (action: ReactNode, selecting?: boolean, menuItems?: ReactNode) => ReactNode; pathFolders?: SecretFolder[]; empty?: boolean; children?: ReactNode }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization!.id
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const router = useRouter({ warn: false })
  const allowNavigation = useRef(false)
  const leftWhileSaving = useRef(false)
  const { queryKey } = secretFolderQueryOptions(user.id, organizationID, organization!.role, onSignedOut)
  const request = useRef<AbortController>(null)
  const formRef = useRef<HTMLFormElement>(null)
  const firstKeyRef = useRef<HTMLInputElement>(null)
  const saveFailedDialog = useRef<HTMLDialogElement>(null)
  const createRef = useRef<HTMLButtonElement>(null)
  const shortcuts = useKeyboardShortcuts()
  useShiftShortcut('n', createRef, shortcuts)
  const [deleted, setDeleted] = useState<string[]>([])
  const [moving, setMoving] = useState<{ keys: string[]; fromSelection?: boolean } | null>(null)
  const { selecting, selected, toggle, selectAll, start, cancel } = useSecretSelection(keys)
  const wasSelecting = useRef(false)
  const movedBar = useContext(MovedSecretContext)
  const [notes, setNotes] = useState<Record<string, string>>({})
  const [editingNote, setEditingNote] = useState<string | null>(null)
  const [editingKey, setEditingKey] = useState<string | null>(null)
  const [reading, setReading] = useState<Reading | null>(null)
  const [allDrafts, setDrafts] = useState<SecretDraft[]>([])
  const [error, setError] = useState<{ kind: 'network' } | { kind: 'rejected'; message: string } | { kind: 'failed'; requestId: string | null } | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  useLayoutEffect(() => {
    if (reading?.status !== 'loading') return
    const controller = request.current
    return () => controller?.abort()
  }, [reading])

  const marked = deleted.filter((key) => keys.includes(key))
  const remainingDrafts = allDrafts.filter(({ original }) => !original || keys.includes(original.key))
  const noteKeys = Object.keys(notes)
  const remainingNoteKeys = noteKeys.filter((key) => keys.includes(key))
  if (marked.length !== deleted.length) setDeleted(marked)
  if (remainingDrafts.length !== allDrafts.length) setDrafts(remainingDrafts)
  if (remainingNoteKeys.length !== noteKeys.length) setNotes(Object.fromEntries(remainingNoteKeys.map((key) => [key, notes[key]])))
  if (editingKey !== null && !keys.includes(editingKey)) setEditingKey(null)
  if (editingNote !== null && !keys.includes(editingNote)) setEditingNote(null)
  if (reading && !keys.includes(reading.key)) setReading(null)

  const drafts = remainingDrafts.filter(({ original }) => !original || !marked.includes(original.key))
  const newDrafts = drafts.filter(({ original }) => !original)
  const savedNote = (key: string) => details?.[key]?.note ?? ''
  const noted = remainingNoteKeys.filter((key) => !marked.includes(key) && notes[key] !== savedNote(key))
  const count = new Set([...drafts.filter(isChanged).map(({ id, original }) => original?.key ?? id), ...noted, ...marked]).size
  const isPending = (key: string) => marked.includes(key) || noted.includes(key) || drafts.some((draft) => draft.original?.key === key && isChanged(draft))
  function pathDetails(draft: SecretDraft) {
    const slash = draft.key.lastIndexOf('/')
    const relative = draft.key.slice(0, slash)
    const target = [folder, relative].filter(Boolean).join('/')
    const key = draft.key.slice(slash + 1)
    const issue = !isChanged(draft) ? null : slash <= 0 ? 'Enter a folder and a key, such as production/API_KEY.' : folderIssue(target, pathFolders!) || (!key ? 'Enter a key.' : draftIssue({ ...draft, key }, [], pathFolders!.find((item) => item.folder === target)?.keys ?? []))
    return { target, key, issue }
  }
  const invalid = drafts.some((draft) => pathFolders ? pathDetails(draft).issue : draftIssue(draft, drafts, keys))
  const saveBar = useSaveBar(count > 0)
  const { saving, saved, setSaveState } = saveBar
  const move = movedBar?.move
  const undoDisabled = !!move && ((move.to === folder && move.keys.some(isPending)) || drafts.some((draft) => {
    const { target, key } = pathFolders ? pathDetails(draft) : { target: folder, key: draft.key }
    return target === move.from && move.keys.includes(key) && isChanged(draft)
  }))

  useEffect(() => {
    if (wasSelecting.current && !selecting) focusFolderMenu()
    wasSelecting.current = selecting
  }, [selecting])

  function deleteSelected() {
    setDeleted(selected)
    cancel()
    if (saved) setSaveState('idle')
  }

  function changeDrafts(next: SetStateAction<SecretDraft[]>) {
    setDrafts(next)
    setError(null)
    if (saved) setSaveState('idle')
  }

  function changeNote(key: string, note: string) {
    setNotes((current) => ({ ...current, [key]: note }))
    setError(null)
    if (saved) setSaveState('idle')
  }

  function cancelNote(key: string) {
    setNotes((current) => Object.fromEntries(Object.entries(current).filter(([item]) => item !== key)))
    setEditingNote(null)
  }

  function discard() {
    request.current?.abort()
    setReading(null)
    changeDrafts([])
    setDeleted([])
    setNotes({})
    setEditingNote(null)
    setEditingKey(null)
  }

  function folderChanges(): SecretChange[] {
    const changes = toChanges(drafts)
    for (const key of noted) {
      const change = changes.find((item) => item.key === key)
      if (change) change.note = notes[key]
      else changes.push({ key, note: notes[key] })
    }
    return [...changes, ...marked.map((key) => ({ key, delete: true as const }))]
  }

  function rename(key: string, next: string) {
    const draft: SecretDraft = { id: `edit-${key}`, key: next, value: '', original: { key, value: '' }, unread: true }
    changeDrafts([...allDrafts.filter((item) => item.original?.key !== key), draft])
  }

  function closeRename(key: string, restore: boolean) {
    setEditingKey((current) => current === key ? null : current)
    setDrafts((current) => current.filter((draft) => !draft.unread || draft.original!.key !== key || (!restore && isChanged(draft))))
  }

  async function read(key: string, onValue: (value: string) => void) {
    request.current?.abort()
    const { signal } = request.current = new AbortController()
    setReading({ key, status: 'loading' })
    const result = await readSecretValue(organizationID, folder, key, signal).catch(() => 'failed' as const)
    if (signal.aborted) return
    if (result === 'signed-out') { onSignedOut(); return }
    if (result === 'unavailable') void queryClient.invalidateQueries({ queryKey })
    if (typeof result === 'object') onValue(result.value)
    else setReading({ key, status: 'failed' })
  }

  function edit(key: string) {
    setDrafts((current) => current.filter((draft) => !draft.original || isChanged(draft)))
    void read(key, (value) => {
      setReading(null)
      setEditingKey(null)
      setDrafts((current) => [...current.filter((draft) => draft.original?.key !== key), { id: `edit-${key}`, key: current.find((draft) => draft.original?.key === key)?.key ?? key, value, original: { key, value } }])
    })
  }

  function mark(key: string, remove: boolean) {
    request.current?.abort()
    setReading(null)
    if (remove) {
      setDrafts((current) => current.flatMap((draft): SecretDraft[] => {
        const { original } = draft
        if (original?.key !== key || draft.value !== original.value) return [draft]
        if (draft.key === key) return []
        return [{ ...draft, value: '', original: { key, value: '' }, unread: true }]
      }))
      setEditingKey((current) => current === key ? null : current)
      setEditingNote((current) => current === key ? null : current)
    }
    setDeleted((current) => remove ? [...current, key] : current.filter((item) => item !== key))
    setError(null)
    if (saved) setSaveState('idle')
    window.requestAnimationFrame(() => document.querySelector<HTMLButtonElement>(`button[aria-label="${remove ? 'Undo delete' : 'More actions for'} ${key}"]`)?.focus())
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!count || invalid || saving || saved) return
    const form = event.currentTarget
    const location = router?.history.location
    const target = pathFolders ? pathDetails(drafts[0]).target : folder
    const changes = pathFolders ? toChanges([{ ...drafts[0], key: pathDetails(drafts[0]).key }]) : folderChanges()
    leftWhileSaving.current = false
    request.current?.abort()
    setReading(null)
    setSaveState('saving')
    setError(null)
    try {
      const result = await saveSecrets(organizationID, target, changes)
      if (result === 'signed-out') { onSignedOut(); return }
      if (result === 'saved') queryClient.setQueryData<SecretFolder[]>(queryKey, (folders) => folders && applyChanges(folders, target, changes))
      void queryClient.invalidateQueries({ queryKey })
      if (result === 'saved') {
        setDrafts([])
        setDeleted([])
        setNotes({})
        setEditingNote(null)
        setEditingKey(null)
        if (pathFolders && !leftWhileSaving.current && formRef.current === form && router?.history.location === location) {
          allowNavigation.current = true
          void navigate({ to: organizationPath(organizationID, `/secrets/${target}`) })
        }
      } else setError({ kind: 'rejected', message: result.message })
      setSaveState(result === 'saved' ? 'saved' : 'idle')
    } catch (failure) {
      setSaveState('idle')
      if (failure instanceof RequestError) {
        setError({ kind: 'failed', requestId: failure.requestId })
        if (saveFailedDialog.current) openDialog(saveFailedDialog.current)
      } else setError({ kind: 'network' })
    }
  }

  const noteCell = (key: string) => {
    const isDeleted = marked.includes(key)
    const value = isDeleted ? savedNote(key) : notes[key] ?? savedNote(key)
    if (selecting) return <span className="secret-field secret-toggle" title={value || undefined}>{value || '—'}</span>
    return editingNote === key && !isDeleted
      ? <NoteInput name={key} value={value} disabled={saving} autoFocus onChange={(note) => changeNote(key, note)} onBlur={() => setEditingNote((current) => current === key ? null : current)} onCancel={() => cancelNote(key)} />
      : <NoteToggle name={key} value={value} disabled={saving || isDeleted} onClick={() => setEditingNote(key)} />
  }

  const row = (draft: SecretDraft) => (
    <DraftRow key={draft.id} draft={draft} issue={pathFolders ? pathDetails(draft).issue : draftIssue(draft, drafts, keys)} hint={pathFolders && !pathDetails(draft).issue && isChanged(draft) && !pathFolders.some((item) => item.folder === pathDetails(draft).target) ? `Creates folder ${pathDetails(draft).target}` : undefined} pathMode={!!pathFolders} disabled={saving} keyRef={draft === drafts[0] ? firstKeyRef : undefined}
      onChange={(change) => changeDrafts(allDrafts.map((item) => item.id === draft.id ? { ...item, ...change } : item))}
      onRemove={() => changeDrafts((current) => current.filter(({ id }) => id !== draft.id))} onDelete={() => mark(draft.original!.key, true)} moveDisabled={!!draft.original && isPending(draft.original.key)} onMove={() => setMoving({ keys: [draft.original!.key] })} folder={folder}
      noteCell={draft.original ? noteCell(draft.original.key) : <NoteInput name={draft.key || 'new secret'} value={draft.note ?? ''} disabled={saving} onChange={(note) => changeDrafts(allDrafts.map((item) => item.id === draft.id ? { ...item, note } : item))} />}
      expiresOn={draft.original ? details?.[draft.original.key]?.expiresOn : undefined} />
  )

  const create = <Button ref={createRef} variant="primary" disabled={saving} aria-label="Create secret" aria-keyshortcuts={shortcuts ? 'Shift+N' : undefined} data-tooltip={shortcuts && !saving ? 'Create secret  ⇧N' : undefined} onClick={() => { if (pathFolders && drafts.length) firstKeyRef.current?.focus(); else changeDrafts([newDraft(), ...allDrafts]) }}>Create secret</Button>
  const selectionActions = (
    <>
      <span className="secret-selected-count" role="status">{selected.length} selected</span>
      <Button autoFocus onClick={cancel}>Cancel</Button>
      <Button variant="dangerOutline" disabled={!selected.length} onClick={deleteSelected}>Delete</Button>
      <Button variant="primary" disabled={!selected.length} onClick={() => setMoving({ keys: selected, fromSelection: true })}>Move</Button>
    </>
  )
  const selectItem = !pathFolders && keys.length > 0 && (
    <>
      <button className="account-menu-item" type="button" disabled={count > 0 || saving} onClick={(event) => { event.currentTarget.closest<HTMLElement>('[popover]')!.hidePopover(); discard(); start() }}>Select</button>
      <hr className="account-menu-divider" />
    </>
  )
  return (
    <>
      {selecting ? header(selectionActions, true) : header(empty && !drafts.length ? null : create, false, selectItem)}
      <form ref={formRef} className="secret-form" onSubmit={(event) => void save(event)} onKeyDown={(event) => {
        // https://bugs.webkit.org/show_bug.cgi?id=165004
        if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229 || !(event.target as Element).matches('.secret-input')) return
        event.preventDefault()
        event.currentTarget.requestSubmit()
      }}>
        {error?.kind === 'rejected' && <p className="secret-error" role="alert">{error.message}</p>}
        {(!pathFolders || drafts.length > 0) && <div className={`account-table secret-table${selecting ? ' secret-selecting' : ''}`}>
          <table>
            <thead><tr><th>{selecting && <span className="secret-select-all"><input className="secret-select" type="checkbox" aria-label="Select all secrets" checked={selected.length === keys.length}
              ref={(input) => { if (input) input.indeterminate = selected.length > 0 && selected.length < keys.length }}
              onChange={(event) => selectAll(event.currentTarget.checked)} /></span>}Secret</th><th>Value</th><th>Note</th><th>Expires</th><th /></tr></thead>
            <tbody>
              {newDrafts.map(row)}
              {keys.map((key) => {
                const draft = drafts.find(({ original }) => original?.key === key)
                if (draft && !draft.unread) return row(draft)
                const isDeleted = marked.includes(key)
                const isSelected = selected.includes(key)
                const name = draft?.key ?? key
                const issue = draft ? draftIssue(draft, drafts, keys) : null
                return (
                  <tr key={key} className={isDeleted ? "secret-deleted" : isSelected ? "secret-selected" : undefined} onClick={selecting ? (event) => toggle(key, event.shiftKey) : undefined}>
                    <td className="secret-key">{selecting ? <input className="secret-select secret-key-icon" type="checkbox" aria-label={`Select ${key}`} checked={isSelected} readOnly /> : <KeyIcon name={name} />}
                      {selecting ? <div className="secret-key-name"><span className="secret-field secret-field-code secret-toggle" title={key}>{key}</span></div>
                        : <KeyCell original={key} name={name} issue={issue} editing={editingKey === key} disabled={saving || isDeleted} onEdit={() => setEditingKey(key)} onChange={(next) => rename(key, next)} onClose={(restore) => closeRename(key, restore)} />}</td>
                    <td>{selecting ? <div className="secret-value"><span className="secret-field secret-field-code secret-toggle" aria-hidden>••••••••••••</span></div> : <SecretValue name={key} folder={folder} reading={reading?.key === key ? reading : null} deleted={isDeleted} disabled={saving} onEdit={() => edit(key)} />}</td>
                    <td className="secret-note">{noteCell(key)}</td>
                    <td className="secret-expiry"><Expiry expiresOn={details?.[key]?.expiresOn} /></td>
                    <td className="account-table-actions">
                      {selecting ? null : isDeleted
                        ? <IconButton shape="square" aria-label={`Undo delete ${key}`} disabled={saving} onClick={() => mark(key, false)}><Undo2 size={14} aria-hidden /></IconButton>
                        : <SecretRowMenu name={key} disabled={saving} moveDisabled={isPending(key)} onMove={() => setMoving({ keys: [key] })} onDelete={() => mark(key, true)} />}
                    </td>
                  </tr>
                )
              })}
              {!keys.length && !newDrafts.length && <tr><td className="account-table-empty" colSpan={5}>No secrets in this folder yet</td></tr>}
            </tbody>
          </table>
        </div>}
        {empty && !drafts.length && <div className="secrets-empty"><h2>No secrets yet</h2>{create}</div>}
        {children}
        {(saveBar.mounted || movedBar?.move) && <div className="secret-bars">
          {movedBar?.move && <MovedBar bar={movedBar} undoDisabled={undoDisabled} />}
          {saveBar.mounted && <SaveBar saveBar={saveBar} count={count} networkError={error?.kind === 'network'} saveDisabled={invalid} onDiscard={discard} />}
        </div>}
      </form>
      {moving && <MoveSecretDialog secretKeys={moving.keys} folder={folder} onClose={() => setMoving(null)} onMoved={() => { if (moving.fromSelection) cancel() }} />}
      <SaveFailedDialog dialogRef={saveFailedDialog} formRef={formRef} nameInputRef={firstKeyRef} requestId={error?.kind === 'failed' ? error.requestId : null} />
      <UnsavedChangesDialog unsaved={count > 0} saving={saving} allowNavigation={allowNavigation} onLeaveWhileSaving={() => { leftWhileSaving.current = true }} />
    </>
  )
}

function focusFolderMenu() {
  window.requestAnimationFrame(() => {
    if (document.activeElement === document.body) document.querySelector<HTMLButtonElement>('button[popovertarget="folder-menu"]')?.focus()
  })
}

function DraftRow({ draft, issue, hint, pathMode, disabled, keyRef, onChange, onRemove, onDelete, moveDisabled, onMove, folder, noteCell, expiresOn }: { noteCell: ReactNode; expiresOn?: string; draft: SecretDraft; issue: string | null; hint?: string; pathMode: boolean; disabled: boolean; keyRef?: Ref<HTMLInputElement>; onChange: (change: Partial<SecretDraft>) => void; onRemove: () => void; onDelete: () => void; moveDisabled: boolean; onMove: () => void; folder: string }) {
  const issueId = useId()
  const { key, value, original } = draft
  const name = original?.key ?? (key || 'new secret')
  return (
    <tr className="secret-draft" onBlur={(event) => { const row = event.currentTarget; queueMicrotask(() => { if (original && !isChanged(draft) && !row.contains(document.activeElement)) onRemove() }) }} onKeyDown={(event) => { if (event.key === 'Escape' && original && !(event.target as Element).closest('[popover], [popovertarget]')) { event.preventDefault(); onRemove() } }} onMouseDown={(event) => { if ((event.target as HTMLElement).closest('button')) event.preventDefault() }}>
      <td className={original ? 'secret-key' : undefined}>
        {original && <KeyIcon name={key} />}
        <div className={original ? 'secret-key-name' : undefined}><input ref={keyRef} className="secret-field secret-field-code secret-input" aria-label={`Key of ${name}`} placeholder={pathMode ? "folder/KEY_NAME" : "KEY_NAME"} autoComplete="off" autoCapitalize="characters" spellCheck={false}
          autoFocus={!original} value={key} disabled={disabled} aria-invalid={issue ? true : undefined} aria-describedby={issueId} onInput={(event) => onChange({ key: event.currentTarget.value })} />
        <p id={issueId} className={issue ? "secret-error" : "secret-hint"} role="status">{issue || hint}</p></div>
      </td>
      <td>
        <div className="secret-value"><textarea className="secret-field secret-field-code secret-input" aria-label={`Value of ${name}`} placeholder="Value" rows={1} autoComplete="off" autoCapitalize="none" spellCheck={false}
          autoFocus={!!original} value={value} disabled={disabled}
          onInput={(event) => onChange({ value: original?.value.includes('\r\n') ? event.currentTarget.value.replaceAll('\n', '\r\n') : event.currentTarget.value })} />{original && <CopyValue name={original.key} folder={folder} value={value} />}</div>
      </td>
      <td className="secret-note">{noteCell}</td>
      <td className="secret-expiry"><Expiry expiresOn={expiresOn} /></td>
      <td className="account-table-actions">
        {original
          ? <SecretRowMenu name={original.key} disabled={disabled} moveDisabled={moveDisabled} onMove={onMove} onDelete={onDelete} />
          : <IconButton shape="square" aria-label={`Remove ${name}`} disabled={disabled} onClick={onRemove}><X size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden /></IconButton>}
      </td>
    </tr>
  )
}

function KeyIcon({ name }: { name: string }) {
  const shown = useSecretIcons()
  const icon = providerIcon(name)
  if (!shown) return null
  return icon
    ? <svg className="secret-key-icon" width={16} height={16} viewBox={icon.viewBox} fill={icon.color} aria-hidden><path d={icon.path} /></svg>
    : <KeyRound className="secret-key-icon secret-key-icon-fallback" size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
}

function KeyCell({ original, name, issue, editing, disabled, onEdit, onChange, onClose }: { original: string; name: string; issue: string | null; editing: boolean; disabled: boolean; onEdit: () => void; onChange: (name: string) => void; onClose: (restore: boolean) => void }) {
  const issueId = useId()
  return (
    <div className="secret-key-name">
      {editing
        ? <input className="secret-field secret-field-code secret-input" aria-label={`Key of ${original}`} autoComplete="off" autoCapitalize="characters" spellCheck={false} autoFocus value={name} disabled={disabled}
          aria-invalid={issue ? true : undefined} aria-describedby={issue ? issueId : undefined} onInput={(event) => onChange(event.currentTarget.value)} onBlur={() => onClose(false)}
          onKeyDown={(event) => { if (event.key === 'Escape') { event.preventDefault(); onClose(true) } }} />
        : <button className="secret-field secret-field-code secret-toggle" type="button" title={name} aria-label={`Rename ${original}`} disabled={disabled} onClick={onEdit}>{name}</button>}
      {issue && <p id={issueId} className="secret-error" role="status">{issue}</p>}
    </div>
  )
}

function UnsavedChangesDialog({ unsaved, saving, allowNavigation, onLeaveWhileSaving }: { unsaved: boolean; saving: boolean; allowNavigation: RefObject<boolean>; onLeaveWhileSaving: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const descriptionId = useId()
  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => !allowNavigation.current && (unsaved || saving) && next.pathname !== current.pathname && next.pathname !== '/signin',
    enableBeforeUnload: () => unsaved,
    withResolver: true,
  })
  const blocked = blocker.status === 'blocked'
  useEffect(() => {
    if (!dialog.current) return
    if (blocked && (unsaved || saving)) {
      if (!dialog.current.open) openDialog(dialog.current)
    } else if (dialog.current.open) dialog.current.close()
  }, [blocked, unsaved, saving])
  return (
    <Dialog ref={dialog} title={saving ? 'Leave while saving?' : 'Discard unsaved changes?'} describedBy={descriptionId} cancelLabel={saving ? 'Stay' : 'Keep editing'} onClose={() => blocker.reset?.()}
      action={<Button variant="danger" onClick={() => {
        if (saving) onLeaveWhileSaving()
        blocker.proceed?.()
      }}>{saving ? 'Leave' : 'Discard'}</Button>}>
      <p id={descriptionId}>{saving ? 'Your changes are being saved. Leaving will not cancel the request.' : 'If you leave this folder, your changes will be lost.'}</p>
    </Dialog>
  )
}

function SecretValue({ name, folder, reading, deleted, disabled, onEdit }: { name: string; folder: string; reading: Reading | null; deleted: boolean; disabled: boolean; onEdit: () => void }) {
  return (
    <div className="secret-value">
      <button className="secret-field secret-field-code secret-toggle" type="button" aria-label={`Edit ${name}`} disabled={deleted || disabled} aria-busy={reading?.status === 'loading' || undefined} onClick={onEdit}><span aria-hidden>••••••••••••</span></button>
      {!deleted && <CopyValue name={name} folder={folder} value={undefined} />}
      {reading?.status === 'failed' && <span className="secret-value-error" role="alert">Could not show the value. Try again.</span>}
    </div>
  )
}

function CopyValue({ name, folder, value }: { name: string; folder: string; value: string | undefined }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const queryClient = useQueryClient()
  const { queryKey } = secretFolderQueryOptions(user.id, organization!.id, organization!.role, onSignedOut)
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  const pending = useRef(false)
  const request = useRef<AbortController>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(null)
  useEffect(() => () => { request.current?.abort(); if (timer.current) clearTimeout(timer.current) }, [])
  const label = status === 'copied' ? `${name} copied` : status === 'failed' ? 'Copy failed. Try again.' : `Copy ${name}`

  async function readBlob(signal: AbortSignal) {
    const result = await readSecretValue(organization!.id, folder, name, signal)
    if (result === 'signed-out' && !signal.aborted) onSignedOut()
    if (result === 'unavailable') void queryClient.invalidateQueries({ queryKey })
    if (typeof result !== 'object') throw new Error('Secret value unavailable')
    return new Blob([result.value], { type: 'text/plain' })
  }

  function copy() {
    if (pending.current) return
    pending.current = true
    if (timer.current) clearTimeout(timer.current)
    setStatus('idle')
    const controller = request.current = new AbortController()
    try {
      const write = value !== undefined
        ? window.navigator.clipboard.writeText(value)
        : window.navigator.clipboard.write([new ClipboardItem({ 'text/plain': readBlob(controller.signal) })])
      void write.then(() => {
        if (controller.signal.aborted) return
        setStatus('copied')
        timer.current = setTimeout(() => setStatus('idle'), 2000)
      }, () => { if (!controller.signal.aborted) setStatus('failed') }).finally(() => { pending.current = false })
    } catch {
      controller.abort()
      pending.current = false
      setStatus('failed')
    }
  }

  return (
    <>
      <IconButton shape="square" aria-label={label} title={label} onClick={copy}>
        {status === 'copied' ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
      </IconButton>
      <span className="visually-hidden" role="status">{status === 'idle' ? '' : label}</span>
      {status === 'failed' && <span className="secret-value-error" role="alert">Could not copy the value. Try again.</span>}
    </>
  )
}
