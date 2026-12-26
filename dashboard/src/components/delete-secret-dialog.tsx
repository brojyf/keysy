import { useQueryClient } from '@tanstack/react-query'
import { useId, useState, type MouseEvent, type Ref } from 'react'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import { closeDialog } from '../lib/dialog-controls'
import { applyChanges, type SecretChange } from '../lib/secret-drafts'
import { saveSecrets, secretFolderQueryOptions, type SecretFolder } from '../lib/secret-queries'

export default function DeleteSecretDialog({ ref, folder, name }: { ref: Ref<HTMLDialogElement>; folder: string; name: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const queryClient = useQueryClient()
  const { queryKey } = secretFolderQueryOptions(user.id, organization!.id, organization!.role, onSignedOut)
  const descriptionId = useId()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  async function remove(event: MouseEvent<HTMLButtonElement>) {
    const dialog = event.currentTarget.closest('dialog')!
    if (pending || dialog.hasAttribute('data-closing')) return
    const changes: SecretChange[] = [{ key: name, delete: true }]
    setPending(true)
    setError('')
    const result = await saveSecrets(organization!.id, folder, changes).catch(() => ({ message: `Could not delete ${name}. Try again.` }))
    setPending(false)
    if (result === 'signed-out') { onSignedOut(); return }
    if (result === 'saved') {
      await closeDialog(dialog)
      queryClient.setQueryData<SecretFolder[]>(queryKey, (folders) => folders && applyChanges(folders, folder, changes))
    } else setError(result.message)
    void queryClient.invalidateQueries({ queryKey })
  }

  return (
    <Dialog ref={ref} title={`Delete ${name}?`} describedBy={descriptionId} closable={!pending} onClose={() => setError('')} action={
      <Button variant="danger" disabled={pending} onClick={(event) => void remove(event)}>{pending ? 'Deleting...' : 'Delete'}</Button>
    }>
      <p id={descriptionId}>The key and its value will be deleted from {folder}. This can’t be undone.</p>
      {error && <p className="dialog-error" role="alert">{error}</p>}
    </Dialog>
  )
}
