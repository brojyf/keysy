// Figma People · Invitations › Cancel invitation (pending) and Delete invitation (expired).
import { useEffect, useId, useRef, useState, type MouseEvent, type RefObject } from 'react'
import { closeDialog } from '../lib/dialog-controls'
import { useCancelInvitation, type Invitation } from '../lib/invitation-queries'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'

// The parent remounts this dialog on every open, so no error stays from an earlier invitation.
export default function CancelInvitationDialog({ dialogRef, invitation }: {
  dialogRef: RefObject<HTMLDialogElement | null>
  invitation: Invitation
}) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const cancelInvitation = useCancelInvitation(user.id, organization?.id ?? '', onSignedOut, invitation.status)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  const expired = invitation.status === 'expired'
  const descriptionId = useId()

  async function confirm(event: MouseEvent<HTMLButtonElement>) {
    const dialog = event.currentTarget.closest('dialog')!
    if (pending || dialog.hasAttribute('data-closing')) return
    setPending(true)
    setError('')
    try {
      await cancelInvitation(invitation.id)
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
      title={expired ? 'Delete invitation?' : 'Cancel invitation?'}
      describedBy={descriptionId}
      closable={!pending}
      action={<Button variant="danger" disabled={pending} onClick={confirm}>{expired ? 'Delete' : 'Confirm'}</Button>}
    >
      <p id={descriptionId}>{expired
        ? `The expired invitation for ${invitation.email} will be deleted. You can invite this email again.`
        : `The invitation for ${invitation.email} will be cancelled, and its link will stop working. You can invite this email again.`}</p>
      {error && <p className="dialog-error" role="alert">{error}</p>}
    </Dialog>
  )
}
