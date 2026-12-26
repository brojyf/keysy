import { useNavigate } from '@tanstack/react-router'
import { useId, useState, type FormEvent, type Ref } from 'react'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import { organizationPath } from '../lib/organization-route'
import { folderIssue } from '../lib/secret-drafts'
import type { SecretFolder } from '../lib/secret-queries'

export default function ChooseFolderDialog({ ref, parent, folders }: { ref: Ref<HTMLDialogElement>; parent: string; folders: SecretFolder[] }) {
  const { organization } = useCurrentUser()
  const navigate = useNavigate()
  const formId = useId()
  const inputId = useId()
  const errorId = useId()
  const initial = parent && `${parent}/`
  const [path, setPath] = useState(initial)
  const issue = folderIssue(path, folders)
  const shownIssue = path !== initial && !path.endsWith('/') ? issue : null

  function open(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (issue) return
    event.currentTarget.closest('dialog')?.close()
    void navigate({ to: organizationPath(organization!.id, `/secrets/${path}`) })
  }

  return (
    <Dialog ref={ref} title="Choose a folder" onClose={() => setPath(initial)} action={<Button variant="primary" type="submit" form={formId} disabled={issue !== null}>Continue</Button>}>
      <form id={formId} onSubmit={open}>
        <div className="dialog-field">
          <label htmlFor={inputId}>Folder</label>
          <input id={inputId} className="account-name" autoComplete="off" autoCapitalize="none" spellCheck={false} placeholder="production/api" value={path}
            aria-invalid={shownIssue ? true : undefined} aria-describedby={errorId} onInput={(event) => setPath(event.currentTarget.value)} />
        </div>
        <p id={errorId} className="dialog-error" role="status">{shownIssue}</p>
      </form>
    </Dialog>
  )
}
