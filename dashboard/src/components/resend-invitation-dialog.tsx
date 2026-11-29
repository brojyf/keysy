// Figma People · Invitations › Resend invitation: the Owner picks the role before renewing an expired invitation.
import { useId, useState, type FormEvent, type RefObject } from 'react'
import { closeDialog } from '../lib/dialog-controls'
import Button from './button'
import Dialog from './dialog'
import InvitationRoleField, { type InvitationRole } from './invitation-role-field'

// The parent remounts this dialog on every open, so the role starts at the invitation's role.
export default function ResendInvitationDialog({ dialogRef, email, initialRole, onResend }: {
  dialogRef: RefObject<HTMLDialogElement | null>
  email: string
  initialRole: InvitationRole
  onResend: (role: InvitationRole) => void
}) {
  const formId = useId()
  const [role, setRole] = useState(initialRole)

  async function resend(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!dialogRef.current || dialogRef.current.hasAttribute('data-closing')) return
    await closeDialog(dialogRef.current)
    onResend(role)
  }

  return (
    <Dialog
      ref={dialogRef}
      title={`Resend invitation to ${email}`}
      action={<Button variant="primary" type="submit" form={formId}>Resend</Button>}
    >
      <form id={formId} onSubmit={(event) => void resend(event)} noValidate>
        <div className="invite-fields">
          <InvitationRoleField name={`${formId}-role`} role={role} legendHidden onChange={setRole} />
        </div>
      </form>
    </Dialog>
  )
}
