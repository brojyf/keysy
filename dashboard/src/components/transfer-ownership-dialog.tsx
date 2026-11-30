import { useEffect, useId, useRef, useState, type MouseEvent, type Ref } from 'react'
import { closeDialog } from '../lib/dialog-controls'
import { MemberDeletingError, useTransferOwnership, type Member } from '../lib/member-queries'
import { useCurrentUser } from './current-user'
import Button from './button'
import Dialog from './dialog'

// Figma People · Members › Transfer ownership: the Owner makes another member the Owner and becomes an Admin.
export default function TransferOwnershipDialog({ ref, member }: { ref: Ref<HTMLDialogElement>; member: Member | undefined }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const transferOwnership = useTransferOwnership(user.id, organization?.id ?? '', onSignedOut)
  const descriptionId = useId()
  const [pending, setPending] = useState(false)
  const [failure, setFailure] = useState<Error | null>(null)
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])

  async function transfer(event: MouseEvent<HTMLButtonElement>) {
    const dialog = event.currentTarget.closest('dialog')!
    if (!member || pending || dialog.hasAttribute('data-closing')) return
    setPending(true)
    setFailure(null)
    try {
      await transferOwnership(member)
      if (mounted.current) void closeDialog(dialog)
    } catch (error) {
      if (mounted.current) setFailure(error as Error)
    } finally {
      if (mounted.current) setPending(false)
    }
  }

  return (
    <Dialog ref={ref} title={member ? `Transfer ownership to ${member.name}?` : ''} describedBy={descriptionId} closable={!pending} onClose={() => setFailure(null)} action={
      <Button variant="danger" disabled={pending || failure instanceof MemberDeletingError} onClick={transfer}>{pending ? 'Transferring...' : 'Transfer ownership'}</Button>
    }>
      <p id={descriptionId}>{member?.name} can rename and delete {organization?.name}. You stay in {organization?.name} as an Admin.</p>
      {failure && <p className="dialog-error" role="alert">{failure.message}</p>}
    </Dialog>
  )
}
