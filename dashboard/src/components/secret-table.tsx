import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { Check, Copy, KeyRound, X } from 'lucide-react'
import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type Ref } from 'react'
import Button from './button'
import { useCurrentUser } from './current-user'
import DeleteSecretDialog from './delete-secret-dialog'
import Dialog from './dialog'
import IconButton from './icon-button'
import MoreMenu from './more-menu'
import SaveBar from './save-bar'
import SaveFailedDialog from './save-failed-dialog'
import { openDialog } from '../lib/dialog-controls'
import { providerIcon } from '../lib/provider-icons'
import { SaveRequestError } from '../lib/save-request-error'
import { applyChanges, draftIssue, isChanged, toChanges, type SecretDraft } from '../lib/secret-drafts'
import { readSecretValue, saveSecrets, secretFolderQueryOptions, type SecretFolder } from '../lib/secret-queries'
import { useSaveBar } from '../lib/use-save-bar'

type Reading = { key: string; status: 'loading' | 'failed' } | { key: string; status: 'shown'; value: string }

let nextDraft = 0
const newDraft = (): SecretDraft => ({ id: `new-${nextDraft++}`, key: '', value: '' })

export default function SecretTable({ folder, keys, header }: { folder: string; keys: string[]; header: (action: ReactNode) => ReactNode }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization!.id
  const queryClient = useQueryClient()
  const { queryKey } = secretFolderQueryOptions(user.id, organizationID, organization!.role, onSignedOut)
  const request = useRef<AbortController>(null)
  const formRef = useRef<HTMLFormElement>(null)
  const firstKeyRef = useRef<HTMLInputElement>(null)
  const saveFailedDialog = useRef<HTMLDialogElement>(null)
  const deleteDialog = useRef<HTMLDialogElement>(null)
  const [deleting, setDeleting] = useState('')
  const [reading, setReading] = useState<Reading | null>(null)
  const [allDrafts, setDrafts] = useState(() => keys.length ? [] : [newDraft()])
  const [error, setError] = useState<{ kind: 'network' } | { kind: 'rejected'; message: string } | { kind: 'failed'; requestId: string | null } | null>(null)
  useEffect(() => () => request.current?.abort(), [])

  const drafts = allDrafts.filter(({ original }) => !original || keys.includes(original.key))
  const newDrafts = drafts.filter(({ original }) => !original)
  const count = drafts.filter(isChanged).length
  const invalid = drafts.some((draft) => draftIssue(draft, drafts, keys))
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

  function toggle(key: string) {
    if (reading?.key === key && reading.status !== 'failed') {
      request.current?.abort()
      setReading(null)
    } else void read(key, (value) => setReading({ key, status: 'shown', value }))
  }

  function edit(key: string, menu: string) {
    document.getElementById(menu)?.hidePopover()
    const open = (value: string) => {
      setReading(null)
      setDrafts((current) => [...current, { id: `edit-${key}`, key, value, original: { key, value } }])
    }
    if (reading?.key === key && reading.status === 'shown') open(reading.value)
    else void read(key, open)
  }

  function requestDelete(key: string, menu: string) {
    document.getElementById(menu)?.hidePopover()
    request.current?.abort()
    setReading(null)
    setDeleting(key)
    if (deleteDialog.current) openDialog(deleteDialog.current)
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!count || invalid || saving || saved) return
    const changes = toChanges(drafts)
    request.current?.abort()
    setReading(null)
    setSaveState('saving')
    setError(null)
    try {
      const result = await saveSecrets(organizationID, folder, changes)
      if (result === 'signed-out') { onSignedOut(); return }
      if (result === 'saved') queryClient.setQueryData<SecretFolder[]>(queryKey, (folders) => folders && applyChanges(folders, folder, changes))
      void queryClient.invalidateQueries({ queryKey })
      if (result === 'saved') setDrafts([])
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
    <DraftRow key={draft.id} draft={draft} issue={draftIssue(draft, drafts, keys)} disabled={saving} keyRef={draft === drafts[0] ? firstKeyRef : undefined}
      onChange={(change) => changeDrafts(allDrafts.map((item) => item.id === draft.id ? { ...item, ...change } : item))}
      onRemove={() => changeDrafts(allDrafts.filter(({ id }) => id !== draft.id))} />
  )

  return (
    <>
      {header(<Button variant="primary" disabled={saving} onClick={() => changeDrafts([newDraft(), ...allDrafts])}>Create secret</Button>)}
      <form ref={formRef} className="secret-form" onSubmit={(event) => void save(event)}>
        {error?.kind === 'rejected' && <p className="secret-error" role="alert">{error.message}</p>}
        <div className="account-table secret-table">
          <table>
            <thead><tr><th>Key</th><th>Value</th><th /></tr></thead>
            <tbody>
              {newDrafts.map(row)}
              {keys.map((key) => {
                const draft = drafts.find(({ original }) => original?.key === key)
                if (draft) return row(draft)
                const menu = `secret-menu-${key}`
                const icon = providerIcon(key)
                return (
                  <tr key={key}>
                    <td className="secret-key">{icon
                      ? <svg className="secret-key-icon" width={16} height={16} viewBox={icon.viewBox} fill={icon.color} aria-hidden><path d={icon.path} /></svg>
                      : <KeyRound className="secret-key-icon secret-key-icon-fallback" size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />}{key}</td>
                    <td><SecretValue name={key} folder={folder} reading={reading?.key === key ? reading : null} onToggle={() => toggle(key)} /></td>
                    <td className="account-table-actions">
                      <MoreMenu id={menu} label={`More actions for ${key}`}>
                        <button className="account-menu-item" type="button" disabled={saving} onClick={() => edit(key, menu)}>Edit</button>
                        <button className="account-menu-item account-menu-sign-out" type="button" disabled={saving} onClick={() => requestDelete(key, menu)}>Delete</button>
                      </MoreMenu>
                    </td>
                  </tr>
                )
              })}
              {!keys.length && !newDrafts.length && <tr><td className="account-table-empty" colSpan={3}>No secrets in this folder</td></tr>}
            </tbody>
          </table>
        </div>
        {saveBar.mounted && <SaveBar saveBar={saveBar} count={count} networkError={error?.kind === 'network'} saveDisabled={invalid} onDiscard={() => changeDrafts([])} />}
      </form>
      <SaveFailedDialog dialogRef={saveFailedDialog} formRef={formRef} nameInputRef={firstKeyRef} requestId={error?.kind === 'failed' ? error.requestId : null} />
      <DeleteSecretDialog ref={deleteDialog} folder={folder} name={deleting} />
      <UnsavedChangesDialog unsaved={count > 0} />
    </>
  )
}

function DraftRow({ draft, issue, disabled, keyRef, onChange, onRemove }: { draft: SecretDraft; issue: string | null; disabled: boolean; keyRef?: Ref<HTMLInputElement>; onChange: (change: Partial<SecretDraft>) => void; onRemove: () => void }) {
  const issueId = useId()
  const { key, value, original } = draft
  const name = original?.key ?? (key || 'new secret')
  return (
    <tr className="secret-draft">
      <td>
        <input ref={keyRef} className="secret-input" aria-label={`Key of ${name}`} placeholder="KEY_NAME" autoComplete="off" autoCapitalize="characters" spellCheck={false}
          autoFocus={!original} value={key} disabled={disabled} aria-invalid={issue ? true : undefined} aria-describedby={issueId} onInput={(event) => onChange({ key: event.currentTarget.value })} />
        <p id={issueId} className="secret-error" role="status">{issue}</p>
      </td>
      <td>
        <textarea className="secret-input" aria-label={`Value of ${name}`} placeholder="Value" rows={1} autoComplete="off" autoCapitalize="none" spellCheck={false}
          autoFocus={!!original} value={value} disabled={disabled}
          onInput={(event) => onChange({ value: original?.value.includes('\r\n') ? event.currentTarget.value.replaceAll('\n', '\r\n') : event.currentTarget.value })} />
      </td>
      <td className="account-table-actions">
        <IconButton shape="square" aria-label={original ? `Cancel editing ${name}` : `Remove ${name}`} disabled={disabled} onClick={onRemove}><X size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden /></IconButton>
      </td>
    </tr>
  )
}

function UnsavedChangesDialog({ unsaved }: { unsaved: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const descriptionId = useId()
  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => unsaved && next.pathname !== current.pathname && next.pathname !== '/signin',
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

function SecretValue({ name, folder, reading, onToggle }: { name: string; folder: string; reading: Reading | null; onToggle: () => void }) {
  const id = useId()
  const shown = reading?.status === 'shown'
  return (
    <div className="secret-value">
      <button className="secret-value-toggle" type="button" aria-label={`${shown ? 'Hide' : 'Show'} ${name}`} aria-describedby={shown ? id : undefined}
        aria-busy={reading?.status === 'loading' || undefined} onClick={onToggle}>
        {shown
          ? <code id={id}>{reading.value || <span className="secret-value-empty">Empty</span>}</code>
          : <span aria-hidden>••••••••••••</span>}
      </button>
      <CopyValue name={name} folder={folder} value={shown ? reading.value : undefined} />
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
