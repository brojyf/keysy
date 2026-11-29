// Figma People · Invitations › Change invitation role: the Owner changes the role of a pending invitation.
import { useEffect, useId, useRef, useState, type FormEvent, type RefObject } from 'react'
import { closeDialog } from '../lib/dialog-controls'
import { useChangeInvitationRole, type Invitation } from '../lib/invitation-queries'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import InvitationRoleField from './invitation-role-field'

// The parent remounts this dialog on every open, so the role starts at the invitation's role.
export default function ChangeInvitationRoleDialog({ dialogRef, invitation }: {
  dialogRef: RefObject<HTMLDialogElement | null>
  invitation: Invitation
}) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const changeRole = useChangeInvitationRole(user.id, organization?.id ?? '', onSignedOut)
  const formId = useId()
  const [role, setRole] = useState(invitation.role)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const dialog = dialogRef.current
    if (!dialog || pending || dialog.hasAttribute('data-closing')) return
    setPending(true)
    setError('')
    try {
      await changeRole(invitation.id, role)
      if (mounted.current) void closeDialog(dialog)
    } catch (failure) {
      if (mounted.current) setError((failure as Error).message)
    } finally {
      if (mounted.current) setPending(false)
    }
  }

  return (
    <Dialog
      ref={dialogRef}
      title={`Change role for ${invitation.email}`}
      closable={!pending}
      action={<Button variant="primary" type="submit" form={formId} disabled={pending}>Change role</Button>}
    >
      <form id={formId} onSubmit={(event) => void submit(event)} noValidate>
        <div className="invite-fields">
          <InvitationRoleField name={`${formId}-role`} role={role} disabled={pending} legendHidden onChange={setRole} />
        </div>
      </form>
      {error && <p className="dialog-error" role="alert">{error}</p>}
    </Dialog>
  )
}
