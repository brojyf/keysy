// Figma People · Invitations: Invite member (Owner) and Invite member · Admin, with the errors in
// Invite member · Email error, Invite member · Limit reached, and Invite member · Send failed.
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useId, useRef, useState, type FormEvent, type Ref } from 'react'
import Button from './button'
import Dialog from './dialog'
import InvitationRoleField, { type InvitationRole } from './invitation-role-field'
import { useCurrentUser } from './current-user'
import { apiFetch } from '../lib/api-client'
import { closeDialog } from '../lib/dialog-controls'
import { organizationPath } from '../lib/organization-route'
import './invite-member-dialog.css'

export default function InviteMemberDialog({ ref, owner }: { ref: Ref<HTMLDialogElement>; owner: boolean }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const client = useQueryClient()
  const navigate = useNavigate()
  const formId = useId()
  const emailId = useId()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<InvitationRole>('developer')
  const [pending, setPending] = useState(false)
  const [inlineError, setInlineError] = useState('')
  const [error, setError] = useState('')
  const submitting = useRef(false)
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  async function invite(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const dialog = event.currentTarget.closest('dialog')
    const address = email.trim()
    if (!address || !organization || submitting.current || dialog?.hasAttribute('data-closing')) return
    submitting.current = true
    setPending(true)
    setInlineError('')
    setError('')
    try {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organization.id)}/invitations`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: address, role: owner ? role : 'developer' }),
      })
      if (response.status === 401) {
        onSignedOut()
        return
      }
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', user.id], exact: true })
      if (response.status === 201) {
        // A first load still running may have been read before this invitation, and invalidating
        // without data reuses it; cancel it so the refetch reads the new invitation.
        await client.cancelQueries({ queryKey: ['invitations', user.id, organization.id] })
        void client.invalidateQueries({ queryKey: ['invitations', user.id, organization.id] })
        // The user may have left the page while the request ran; refresh the cache but stay where they are.
        if (!mounted.current) return
        if (dialog) void closeDialog(dialog)
        void navigate({ to: organizationPath(organization.id, '/people/invitations') })
        return
      }
      const body = await response.json().catch(() => null)
      const code = body?.error?.code
      const message = body?.error?.message
      if (!mounted.current) return
      if (response.status === 409 && code === 'ALREADY_MEMBER') setInlineError(`${address} is already a member.`)
      else if (response.status === 409 && code === 'INVITATION_EXISTS')
        setInlineError(`${address} already has a pending invitation.`)
      else if (response.status === 400 && code === 'INVALID_EMAIL' && typeof message === 'string')
        setInlineError(message)
      else if (response.status === 429 && code === 'INVITATION_LIMIT_REACHED' && typeof message === 'string')
        setError(message)
      else setError('Could not send the invitation. Try again.')
    } catch {
      if (mounted.current) setError('Could not send the invitation. Try again.')
    } finally {
      submitting.current = false
      if (mounted.current) setPending(false)
    }
  }

  return (
    <Dialog
      ref={ref}
      title={owner ? 'Invite member' : 'Invite developer'}
      closable={!pending}
      onClose={() => {
        setEmail('')
        setRole('developer')
        setInlineError('')
        setError('')
      }}
      action={
        <Button variant="primary" type="submit" form={formId} disabled={!email.trim() || pending}>
          {pending ? 'Inviting...' : 'Invite'}
        </Button>
      }
    >
      <form id={formId} onSubmit={invite} noValidate>
        <div className="invite-fields">
          <div className="dialog-field">
            <label htmlFor={emailId}>Email</label>
            <input
              id={emailId}
              className="account-name"
              // type="text": Safari ignores autocomplete="off" on type="email" and offers the user's own addresses.
              // WebKit turns off autocorrect and autocapitalize only for type="email", so set them here.
              type="text"
              inputMode="email"
              autoComplete="off"
              autoCorrect="off"
              autoCapitalize="none"
              value={email}
              disabled={pending}
              aria-invalid={inlineError ? true : undefined}
              aria-describedby={inlineError ? `${emailId}-error` : undefined}
              onInput={(event) => {
                setEmail(event.currentTarget.value)
                setInlineError('')
                setError('')
              }}
            />
            {inlineError && (
              <span id={`${emailId}-error`} className="invite-email-error">
                {inlineError}
              </span>
            )}
          </div>
          {owner && (
            <InvitationRoleField
              name={`${formId}-role`}
              role={role}
              disabled={pending}
              onChange={(option) => {
                setRole(option)
                setError('')
              }}
            />
          )}
        </div>
        {error && (
          <p className="dialog-error" role="alert">
            {error}
          </p>
        )}
      </form>
    </Dialog>
  )
}
