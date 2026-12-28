import { createFileRoute } from '@tanstack/react-router'

import { useRef, useState, type FormEvent } from 'react'
import Button from '../../components/button'
import { useCurrentUser } from '../../components/current-user'
import { apiFetch } from '../../lib/api-client'
import { parseSessionUser } from '../../lib/session-user'
import { SettingsRow, SettingsSection } from '../../components/settings-section'
import SaveBar from '../../components/save-bar'
import SaveFailedDialog from '../../components/save-failed-dialog'
import { parseResponse, RequestError } from '../../lib/request-error'
import { useSaveBar } from '../../lib/use-save-bar'
import ThemeSwitch from '../../components/theme-switch'
import DeleteAccountDialog from '../../components/delete-account-dialog'
import { openDialog } from '../../lib/dialog-controls'
import { setSecretIcons, useSecretIcons } from '../../lib/secret-icons'
import { setKeyboardShortcuts, useKeyboardShortcuts } from '../../lib/keyboard-shortcuts'
import NameInput from '../../components/name-input'
import { validateName } from '../../lib/name-validation'

function GeneralPage() {
  const { user, organizations, onUserChange, onSignedOut, onSignOutRequest } = useCurrentUser()
  const [draft, setDraft] = useState(user.displayName)
  const [error, setError] = useState(false)
  const [pendingAutoApply, setPendingAutoApply] = useState<boolean | null>(null)
  const settingSaving = pendingAutoApply !== null
  const [settingError, setSettingError] = useState(false)
  const secretIcons = useSecretIcons()
  const shortcuts = useKeyboardShortcuts()
  const trimmed = draft.trim()
  const changed = trimmed !== user.displayName
  const nameIssue = validateName(draft)
  const saveBar = useSaveBar(changed)
  const deleteDialog = useRef<HTMLDialogElement>(null)
  const saveFailedDialog = useRef<HTMLDialogElement>(null)
  const formRef = useRef<HTMLFormElement>(null)
  const nameInputRef = useRef<HTMLInputElement>(null)
  const [requestId, setRequestId] = useState<string | null>(null)
  const { saving, saved, setSaveState } = saveBar

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!changed || nameIssue || saving || saved || settingSaving) return
    setSaveState('saving')
    setError(false)
    try {
      const response = await apiFetch('/v0/me', {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ displayName: trimmed }),
      })
      if (response.status === 401) {
        onSignedOut()
        return
      }
      const updated = await parseResponse(response, parseSessionUser)
      setDraft(updated.displayName)
      setSaveState('saved')
      onUserChange(updated)
    } catch (error) {
      if (error instanceof RequestError) {
        setRequestId(error.requestId)
        if (saveFailedDialog.current) openDialog(saveFailedDialog.current)
      } else setError(true)
    } finally {
      setSaveState((state) => state === 'saving' ? 'idle' : state)
    }
  }

  async function toggleAutoApply() {
    if (settingSaving || saving) return
    const agentAutoApply = !user.agentAutoApply
    setPendingAutoApply(agentAutoApply)
    setSettingError(false)
    try {
      const response = await apiFetch('/v0/me', {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ agentAutoApply }),
      })
      if (response.status === 401) { onSignedOut(); return }
      if (!response.ok) throw new Error('Save failed')
      onUserChange(parseSessionUser(await response.json()))
    } catch { setSettingError(true) } finally { setPendingAutoApply(null) }
  }

  return (
    <>
    <form ref={formRef} className={`account-sections${saveBar.mounted ? ' account-sections-editing' : ''}`} onSubmit={save}>
      <SettingsSection title="Profile">
        <SettingsRow label={<label htmlFor="account-name">Name</label>}>
          <NameInput ref={nameInputRef} id="account-name" value={draft} disabled={saving} issue={draft !== user.displayName ? nameIssue : null}
            onInput={(value) => { setDraft(value); setError(false); if (saved) setSaveState('idle') }} />
        </SettingsRow>
        <SettingsRow label="Email">{user.email}</SettingsRow>
        <SettingsRow label="Sign-in method">Google</SettingsRow>
      </SettingsSection>
      <SettingsSection title="Preferences">
        <SettingsRow label="Theme" control>
          <ThemeSwitch />
        </SettingsRow>
        <SettingsRow label="Show secret icons" control>
          <button className="account-switch" type="button" role="switch" aria-checked={secretIcons} aria-label="Show secret icons" onClick={() => setSecretIcons(!secretIcons)} />
        </SettingsRow>
        <SettingsRow label="Use keyboard shortcuts" control>
          <button className="account-switch" type="button" role="switch" aria-checked={shortcuts} aria-label="Use keyboard shortcuts" onClick={() => setKeyboardShortcuts(!shortcuts)} />
        </SettingsRow>
        {organizations.length > 0 && (
          <SettingsRow label="Apply agent changes automatically" control>
            <button className="account-switch" type="button" role="switch" aria-checked={pendingAutoApply ?? user.agentAutoApply} aria-label="Apply agent changes automatically" disabled={settingSaving || saving} onClick={toggleAutoApply} />
            {settingError && <span role="alert">Could not save. Try again.</span>}
          </SettingsRow>
        )}
      </SettingsSection>
      <SettingsSection title="Danger zone" danger>
        <SettingsRow label="Sign out of this device" control>
          <Button variant="dangerOutline" onClick={onSignOutRequest}>Sign out</Button>
        </SettingsRow>
        <SettingsRow label="Delete account" control>
          <Button variant="dangerOutline" onClick={() => { if (deleteDialog.current) openDialog(deleteDialog.current) }}>Delete</Button>
        </SettingsRow>
      </SettingsSection>
      {saveBar.mounted && <SaveBar saveBar={saveBar} networkError={error} saveDisabled={settingSaving || nameIssue !== null} onDiscard={() => { setDraft(user.displayName); setError(false) }} />}
    </form>
    <DeleteAccountDialog ref={deleteDialog} />
    <SaveFailedDialog dialogRef={saveFailedDialog} formRef={formRef} nameInputRef={nameInputRef} requestId={requestId} />
    </>
  )
}

export const Route = createFileRoute('/account/')({ component: GeneralPage, head: () => ({ meta: [{ title: 'Account | Keysy' }] }) })
