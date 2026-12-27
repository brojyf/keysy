import { useQueryClient } from '@tanstack/react-query'
import { useBlocker, useNavigate } from '@tanstack/react-router'
import { Check, Copy, KeyRound, Trash2, Undo2, X } from 'lucide-react'
import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type Ref, type RefObject } from 'react'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import IconButton from './icon-button'
import SaveBar from './save-bar'
import SaveFailedDialog from './save-failed-dialog'
import { openDialog } from '../lib/dialog-controls'
import { useKeyboardShortcuts, useShiftShortcut } from '../lib/keyboard-shortcuts'
import { providerIcon } from '../lib/provider-icons'
import { SaveRequestError } from '../lib/save-request-error'
import { applyChanges, draftIssue, folderIssue, isChanged, toChanges, type SecretDraft } from '../lib/secret-drafts'
import { readSecretValue, saveSecrets, secretFolderQueryOptions, type SecretFolder } from '../lib/secret-queries'
import { useSaveBar } from '../lib/use-save-bar'
import { organizationPath } from '../lib/organization-route'

type Reading = { key: string; status: 'loading' | 'failed' }

let nextDraft = 0
const newDraft = (): SecretDraft => ({ id: `new-${nextDraft++}`, key: '', value: '' })

export default function SecretTable({ folder, keys, header, pathFolders, empty, children }: { folder: string; keys: string[]; header: (action: ReactNode) => ReactNode; pathFolders?: SecretFolder[]; empty?: boolean; children?: ReactNode }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization!.id
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const allowNavigation = useRef(false)
  const { queryKey } = secretFolderQueryOptions(user.id, organizationID, organization!.role, onSignedOut)
  const request = useRef<AbortController>(null)
  const formRef = useRef<HTMLFormElement>(null)
  const firstKeyRef = useRef<HTMLInputElement>(null)
  const saveFailedDialog = useRef<HTMLDialogElement>(null)
  const createRef = useRef<HTMLButtonElement>(null)
  const shortcuts = useKeyboardShortcuts()
  useShiftShortcut('n', createRef, shortcuts)
  const [deleted, setDeleted] = useState<string[]>([])
  const [reading, setReading] = useState<Reading | null>(null)
  const [allDrafts, setDrafts] = useState(() => keys.length || pathFolders ? [] : [newDraft()])
  const [error, setError] = useState<{ kind: 'network' } | { kind: 'rejected'; message: string } | { kind: 'failed'; requestId: string | null } | null>(null)
  useEffect(() => () => request.current?.abort(), [])

  const drafts = allDrafts.filter(({ original }) => !original || keys.includes(original.key))
  const newDrafts = drafts.filter(({ original }) => !original)
  const marked = deleted.filter((key) => keys.includes(key))
  const count = drafts.filter(isChanged).length + marked.length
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

  function changeDrafts(next: SecretDraft[]) {
    setDrafts(next)
    setError(null)
    if (saved) setSaveState('idle')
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
      setDrafts((current) => [...current, { id: `edit-${key}`, key, value, original: { key, value } }])
    })
  }

  function mark(key: string, remove: boolean) {
    request.current?.abort()
    setReading(null)
    setDrafts((current) => current.filter((draft) => draft.original?.key !== key))
    setDeleted((current) => remove ? [...current, key] : current.filter((item) => item !== key))
    setError(null)
    if (saved) setSaveState('idle')
    window.requestAnimationFrame(() => document.querySelector<HTMLButtonElement>(`button[aria-label="${remove ? 'Undo delete' : 'Delete'} ${key}"]`)?.focus())
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!count || invalid || saving || saved) return
    const target = pathFolders ? pathDetails(drafts[0]).target : folder
    const changes = pathFolders ? [{ key: pathDetails(drafts[0]).key, value: drafts[0].value }] : [...toChanges(drafts), ...marked.map((key) => ({ key, delete: true as const }))]
    request.current?.abort()
    setReading(null)
    setSaveState('saving')
    setError(null)
    try {
      const result = await saveSecrets(organizationID, target, changes)
      if (result === 'signed-out') { onSignedOut(); return }
      if (result === 'saved') queryClient.setQueryData<SecretFolder[]>(queryKey, (folders) => folders && applyChanges(folders, target, changes))
      void queryClient.invalidateQueries({ queryKey })
      if (result === 'saved') { setDrafts([]); setDeleted([]); if (pathFolders) { allowNavigation.current = true; void navigate({ to: organizationPath(organizationID, `/secrets/${target}`) }) } }
      else setError({ kind: 'rejected', message: result.message })
      setSaveState(result === 'saved' ? 'saved' : 'idle')
    } catch (failure) {
      setSaveState('idle')
      if (failure instanceof SaveRequestError) {
        setError({ kind: 'failed', requestId: failure.requestId })
        if (saveFailedDialog.current) openDialog(saveFailedDialog.current)
      } else setError({ kind: 'network' })
    }
  }

  const row = (draft: SecretDraft) => (
    <DraftRow key={draft.id} draft={draft} issue={pathFolders ? pathDetails(draft).issue : draftIssue(draft, drafts, keys)} hint={pathFolders && !pathDetails(draft).issue && isChanged(draft) && !pathFolders.some((item) => item.folder === pathDetails(draft).target) ? `Creates folder ${pathDetails(draft).target}` : undefined} pathMode={!!pathFolders} disabled={saving} keyRef={draft === drafts[0] ? firstKeyRef : undefined}
      onChange={(change) => changeDrafts(allDrafts.map((item) => item.id === draft.id ? { ...item, ...change } : item))}
      onRemove={() => changeDrafts(allDrafts.filter(({ id }) => id !== draft.id))} onDelete={() => mark(draft.original!.key, true)} folder={folder} />
  )

  const create = <Button ref={createRef} variant="primary" disabled={saving} aria-label="Create secret" aria-keyshortcuts={shortcuts ? 'Shift+N' : undefined} data-tooltip={shortcuts && !saving ? 'Create secret  ⇧N' : undefined} onClick={() => { if (pathFolders && drafts.length) firstKeyRef.current?.focus(); else changeDrafts([newDraft(), ...allDrafts]) }}>Create secret</Button>
  return (
    <>
      {header(empty && !drafts.length ? null : create)}
      <form ref={formRef} className="secret-form" onSubmit={(event) => void save(event)}>
        {error?.kind === 'rejected' && <p className="secret-error" role="alert">{error.message}</p>}
        {(!pathFolders || drafts.length > 0) && <div className="account-table secret-table">
          <table>
            <thead><tr><th>Key</th><th>Value</th><th /></tr></thead>
            <tbody>
              {newDrafts.map(row)}
              {keys.map((key) => {
                const draft = drafts.find(({ original }) => original?.key === key)
                if (draft) return row(draft)
                const isDeleted = marked.includes(key)
                const icon = providerIcon(key)
                return (
                  <tr key={key} className={isDeleted ? "secret-deleted" : undefined}>
                    <td className="secret-key">{icon
                      ? <svg className="secret-key-icon" width={16} height={16} viewBox={icon.viewBox} fill={icon.color} aria-hidden><path d={icon.path} /></svg>
                      : <KeyRound className="secret-key-icon secret-key-icon-fallback" size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />}{key}</td>
                    <td><SecretValue name={key} folder={folder} reading={reading?.key === key ? reading : null} deleted={isDeleted} disabled={saving} onEdit={() => edit(key)} /></td>
                    <td className={isDeleted ? "account-table-actions" : "account-table-actions secret-delete"}>
                      <IconButton shape="square" aria-label={`${isDeleted ? 'Undo delete' : 'Delete'} ${key}`} disabled={saving} onClick={() => mark(key, !isDeleted)}>
                        {isDeleted ? <Undo2 size={14} aria-hidden /> : <Trash2 size={14} aria-hidden />}
                      </IconButton>
                    </td>
                  </tr>
                )
              })}
              {!keys.length && !newDrafts.length && <tr><td className="account-table-empty" colSpan={3}>No secrets in this folder</td></tr>}
            </tbody>
          </table>
        </div>}
        {empty && !drafts.length && <div className="secrets-empty"><h2>No secrets yet</h2>{create}</div>}
        {children}
        {saveBar.mounted && <SaveBar saveBar={saveBar} count={count} networkError={error?.kind === 'network'} saveDisabled={invalid} onDiscard={() => { changeDrafts([]); setDeleted([]) }} />}
      </form>
      <SaveFailedDialog dialogRef={saveFailedDialog} formRef={formRef} nameInputRef={firstKeyRef} requestId={error?.kind === 'failed' ? error.requestId : null} />
      <UnsavedChangesDialog unsaved={count > 0} allowNavigation={allowNavigation} />
    </>
  )
}

function DraftRow({ draft, issue, hint, pathMode, disabled, keyRef, onChange, onRemove, onDelete, folder }: { draft: SecretDraft; issue: string | null; hint?: string; pathMode: boolean; disabled: boolean; keyRef?: Ref<HTMLInputElement>; onChange: (change: Partial<SecretDraft>) => void; onRemove: () => void; onDelete: () => void; folder: string }) {
  const issueId = useId()
  const { key, value, original } = draft
  const name = original?.key ?? (key || 'new secret')
  return (
    <tr className="secret-draft" onBlur={(event) => { const row = event.currentTarget; queueMicrotask(() => { if (original && !isChanged(draft) && !row.contains(document.activeElement)) onRemove() }) }} onKeyDown={(event) => { if (event.key === 'Escape' && original) { event.preventDefault(); onRemove() } }} onMouseDown={(event) => { if ((event.target as HTMLElement).closest('button')) event.preventDefault() }}>
      <td>
        <input ref={keyRef} className="secret-input" aria-label={`Key of ${name}`} placeholder={pathMode ? "folder/KEY_NAME" : "KEY_NAME"} autoComplete="off" autoCapitalize="characters" spellCheck={false}
          autoFocus={!original} value={key} disabled={disabled} aria-invalid={issue ? true : undefined} aria-describedby={issueId} onInput={(event) => onChange({ key: event.currentTarget.value })} />
        <p id={issueId} className={issue ? "secret-error" : "secret-hint"} role="status">{issue || hint}</p>
      </td>
      <td>
        <div className="secret-value"><textarea className="secret-input" aria-label={`Value of ${name}`} placeholder="Value" rows={1} autoComplete="off" autoCapitalize="none" spellCheck={false}
          autoFocus={!!original} value={value} disabled={disabled}
          onInput={(event) => onChange({ value: original?.value.includes('\r\n') ? event.currentTarget.value.replaceAll('\n', '\r\n') : event.currentTarget.value })} />{original && <CopyValue name={original.key} folder={folder} value={value} />}</div>
      </td>
      <td className={original ? "account-table-actions secret-delete" : "account-table-actions"}>
        <IconButton shape="square" aria-label={original ? `Delete ${name}` : `Remove ${name}`} disabled={disabled} onClick={original ? onDelete : onRemove}>{original ? <Trash2 size={14} aria-hidden /> : <X size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden />}</IconButton>
      </td>
    </tr>
  )
}

function UnsavedChangesDialog({ unsaved, allowNavigation }: { unsaved: boolean; allowNavigation: RefObject<boolean> }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const descriptionId = useId()
  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => !allowNavigation.current && unsaved && next.pathname !== current.pathname && next.pathname !== '/signin',
    enableBeforeUnload: () => unsaved,
    withResolver: true,
  })
  const blocked = blocker.status === 'blocked'
  useEffect(() => { if (blocked && dialog.current && !dialog.current.open) openDialog(dialog.current) }, [blocked])
  return (
    <Dialog ref={dialog} title="Discard unsaved changes?" describedBy={descriptionId} cancelLabel="Keep editing" onClose={() => blocker.reset?.()}
      action={<Button variant="danger" onClick={() => blocker.proceed?.()}>Discard</Button>}>
      <p id={descriptionId}>If you leave this folder, your changes will be lost.</p>
    </Dialog>
  )
}

function SecretValue({ name, folder, reading, deleted, disabled, onEdit }: { name: string; folder: string; reading: Reading | null; deleted: boolean; disabled: boolean; onEdit: () => void }) {
  return (
    <div className="secret-value">
      <button className="secret-value-toggle" type="button" aria-label={`Edit ${name}`} disabled={deleted || disabled} aria-busy={reading?.status === 'loading' || undefined} onClick={onEdit}><span aria-hidden>••••••••••••</span></button>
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
