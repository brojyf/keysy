import { useEffect, useId, useRef, useState, type FormEvent, type Ref } from 'react'
import type { Organization } from '../lib/organization'
import { useCurrentUser } from './current-user'
import Button from './button'
import Dialog from './dialog'

export default function DeleteOrganizationDialog({ ref, organization }: { ref: Ref<HTMLDialogElement>; organization: Organization }) {
  const formID = useId()
  const confirmationID = useId()
  const descriptionID = useId()
  const { deleteOrganization } = useCurrentUser()
  const [confirmation, setConfirmation] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const submitting = useRef(false)
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  const valid = confirmation === organization.name

  async function remove(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!valid || submitting.current || organization.role !== 'owner' || event.currentTarget.closest('dialog')?.hasAttribute('data-closing')) return
    submitting.current = true
    setPending(true)
    setError('')
    try {
      await deleteOrganization(organization.id)
    } catch {
      if (mounted.current) setError('Could not delete the organization. Try again.')
    } finally {
      submitting.current = false
      if (mounted.current) setPending(false)
    }
  }

  return (
    <Dialog ref={ref} title="Delete organization?" describedBy={descriptionID} closable={!pending} onClose={() => { setConfirmation(''); setError('') }} action={
      <Button variant="danger" type="submit" form={formID} disabled={!valid || pending}>{pending ? 'Deleting...' : 'Delete organization'}</Button>
    }>
      <p id={descriptionID}>{organization.name} will no longer be available. You can’t undo this action.</p>
      <form id={formID} className="organization-delete-form" onSubmit={remove} aria-busy={pending}>
        <div className="dialog-field">
          <label htmlFor={confirmationID}>Type <code className="confirm-phrase">{organization.name}</code> to confirm</label>
          <input id={confirmationID} className="account-name" autoComplete="off" value={confirmation} disabled={pending} onInput={(event) => { setConfirmation(event.currentTarget.value); setError('') }} />
        </div>
        {error && <p className="dialog-error" role="alert">{error}</p>}
      </form>
    </Dialog>
  )
}
