// Figma People · Members › Change role: the Owner changes a member role.
import { useEffect, useId, useRef, useState, type FormEvent, type RefObject } from 'react'
import { closeDialog } from '../lib/dialog-controls'
import { useChangeMemberRole, type Member } from '../lib/member-queries'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import InvitationRoleField, { type InvitationRole } from './invitation-role-field'

// The parent remounts this dialog on every open, so the role starts at the member's role.
export default function ChangeMemberRoleDialog({ dialogRef, member }: {
  dialogRef: RefObject<HTMLDialogElement | null>
  member: Member
}) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const changeRole = useChangeMemberRole(user.id, organization?.id ?? '', onSignedOut)
  const formId = useId()
  const openedRole: InvitationRole = member.role === 'admin' ? 'admin' : 'developer'
  const [role, setRole] = useState(openedRole)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const dialog = dialogRef.current
    if (!dialog || pending || dialog.hasAttribute('data-closing')) return
    // An unchanged role would write back a role that another tab may have changed since opening.
    if (role === openedRole) return void closeDialog(dialog)
    setPending(true)
    setError('')
    try {
      await changeRole(member, role)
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
      title={`Change ${member.name}'s role`}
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
