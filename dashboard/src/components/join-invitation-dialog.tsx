import { useEffect, useId, useRef, useState, type MouseEvent, type RefObject } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { closeDialog } from '../lib/dialog-controls'
import { useAcceptInvitation, type InboxInvitation } from '../lib/inbox-queries'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'

export default function JoinInvitationDialog({ dialogRef, invitation, onClose }: {
  dialogRef: RefObject<HTMLDialogElement | null>; invitation: InboxInvitation; onClose: () => void
}) {
  const { user, onSignedOut } = useCurrentUser()
  const accept = useAcceptInvitation(user.id, onSignedOut)
  const navigate = useNavigate()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const mounted = useRef(false)
  const submitting = useRef(false)
  const descriptionID = useId()
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])

  async function join(event: MouseEvent<HTMLButtonElement>) {
    const dialog = event.currentTarget.closest('dialog')!
    if (submitting.current || dialog.hasAttribute('data-closing')) return
    submitting.current = true
    setPending(true)
    setError('')
    try {
      const orgID = await accept(invitation.id)
      if (mounted.current && orgID) {
        await closeDialog(dialog)
        void navigate({ to: '/orgs/$orgId/secrets', params: { orgId: orgID } })
      }
    } catch (failure) {
      if (mounted.current) setError((failure as Error).message || 'Could not join this organization. Try again.')
    } finally { submitting.current = false; if (mounted.current) setPending(false) }
  }

  return <Dialog ref={dialogRef} title={`Join ${invitation.orgName}`} describedBy={descriptionID} onClose={onClose}
    action={<Button variant="primary" disabled={pending} onClick={join}>Join</Button>}>
    <p id={descriptionID}>{invitation.invitedByEmail} invited you to join {invitation.orgName} as {invitation.role === 'admin' ? 'an Admin' : 'a Developer'}.</p>
    {error && <p className="dialog-error" role="alert">{error}</p>}
  </Dialog>
}
