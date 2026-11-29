import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Users } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { flushSync } from 'react-dom'
import { SortableHeader, TableSearch } from './account-table-controls'
import Button from './button'
import CancelInvitationDialog from './cancel-invitation-dialog'
import ChangeInvitationRoleDialog from './change-invitation-role-dialog'
import { useCurrentUser } from './current-user'
import InviteMemberDialog from './invite-member-dialog'
import { InvitationTableSkeleton } from './loading-skeleton'
import MoreMenu from './more-menu'
import { usePeopleNav } from './people-nav'
import ResendFailedDialog from './resend-failed-dialog'
import ResendInvitationDialog from './resend-invitation-dialog'
import SettingsLayout from './settings-layout'
import Toast, { type ToastMessage } from './toast'
import { apiFetch } from '../lib/api-client'
import { openDialog } from '../lib/dialog-controls'
import { expiryLabel } from '../lib/invitation-expiry'
import { invitationQueryOptions, type Invitation } from '../lib/invitation-queries'
import { useTooltipDismissal } from '../lib/use-tooltip-dismissal'

const roleLabels = { admin: 'Admin', developer: 'Developer' }
const statusLabels = { pending: 'Pending', expired: 'Expired' }

// Figma People · Invitations. Every member sees the list; the Owner and Admins get a row menu.
// Resend emails pending invitations again and renews expired ones (the Owner picks the role first).
// Change role (Owner, pending only) and Cancel or Delete each open a dialog.
export default function InvitationList() {
  const { user, organization, onSignedOut } = useCurrentUser()
  const invitationQuery = useQuery({ ...invitationQueryOptions(user.id, organization?.id ?? '', onSignedOut), enabled: !!organization })
  const client = useQueryClient()
  const nav = usePeopleNav('Invitations')
  const tooltipRef = useTooltipDismissal<HTMLDivElement>()
  const inviteDialog = useRef<HTMLDialogElement>(null)
  const failedDialog = useRef<HTMLDialogElement>(null)
  const resendDialog = useRef<HTMLDialogElement>(null)
  // `opening` changes on every open, so the dialog remounts and starts from the invitation's role.
  const [resendTarget, setResendTarget] = useState<{ email: string; role: 'admin' | 'developer'; opening: number } | null>(null)
  const roleDialog = useRef<HTMLDialogElement>(null)
  const cancelDialog = useRef<HTMLDialogElement>(null)
  const [roleTarget, setRoleTarget] = useState<{ invitation: Invitation; opening: number } | null>(null)
  const [cancelTarget, setCancelTarget] = useState<{ invitation: Invitation; opening: number } | null>(null)
  const mounted = useRef(false)
  // Failures wait in line, so a later one never replaces the failure on screen.
  const [failures, setFailures] = useState<Array<{ message: string; requestId: string | null; retry: (() => void) | null }>>([])
  const [sentToast, setSentToast] = useState<ToastMessage | null>(null)
  const dismissToast = useCallback((toastId: number) => setSentToast((current) => (current?.id === toastId ? null : current)), [])
  const failure = failures[0]
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  useEffect(() => {
    if (failure && failedDialog.current && !failedDialog.current.open) openDialog(failedDialog.current)
  }, [failure])
  const [query, setQuery] = useState('')
  const [direction, setDirection] = useState<'ascending' | 'descending'>('ascending')

  const owner = organization?.role === 'owner'
  const hasActions = owner || organization?.role === 'admin'
  const columnCount = hasActions ? 4 : 3
  const search = query.trim().toLowerCase()
  // A failed refetch keeps the old data; never show it after an error.
  const invitations = (invitationQuery.isError ? [] : invitationQuery.data ?? [])
    .filter(({ email }) => email.includes(search))
    .sort((a, b) => (direction === 'ascending' ? 1 : -1) * a.email.localeCompare(b.email))

  async function renew(email: string, role: 'admin' | 'developer') {
    if (!organization) return
    let message = `Keysy couldn't send the invitation to ${email}. Try again in a moment.`
    let requestId: string | null = null
    try {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organization.id)}/invitations`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email, role }),
      })
      if (response.status === 401) {
        onSignedOut()
        return
      }
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', user.id], exact: true })
      const body = response.status === 201 ? null : await response.json().catch(() => null)
      // INVITATION_EXISTS: an earlier click or another admin already renewed it. The database
      // sends no second email, so there is no lock here; the refetch shows the invitation as it is.
      if (response.status === 201 || body?.error?.code === 'INVITATION_EXISTS') {
        void client.invalidateQueries({ queryKey: ['invitations', user.id, organization.id] })
        return
      }
      requestId = response.headers.get('X-Request-ID') || null
      if (response.status === 429 && body?.error?.code === 'INVITATION_LIMIT_REACHED' && typeof body.error.message === 'string') {
        message = body.error.message
      }
    } catch {
      // Network failures use the generic message.
    }
    if (mounted.current) setFailures((current) => [...current, { message, requestId, retry: () => void renew(email, role) }])
  }

  // Resends a pending invitation. Retry shows only when retrying can succeed (network, 5xx, org email limit).
  async function resendPending(id: string, email: string) {
    if (!organization) return
    let message = `Keysy couldn't send the invitation to ${email}. Try again in a moment.`
    let requestId: string | null = null
    let retry: (() => void) | null = () => void resendPending(id, email)
    try {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organization.id)}/invitations/${encodeURIComponent(id)}/resend`, { method: 'POST' })
      if (response.status === 401) {
        onSignedOut()
        return
      }
      if (response.status === 204) {
        if (mounted.current) setSentToast((current) => ({ id: (current?.id ?? 0) + 1, text: `Invitation sent to ${email}` }))
        return
      }
      const body = await response.json().catch(() => null)
      const code = body?.error?.code
      if (response.status === 403 || code === 'ORG_NOT_FOUND') void client.invalidateQueries({ queryKey: ['organizations', user.id], exact: true })
      // A 403 can also mean the Owner changed the invitation's role.
      if (response.status === 403 || code === 'INVITATION_NOT_FOUND' || code === 'INVITATION_EXPIRED') void client.invalidateQueries({ queryKey: ['invitations', user.id, organization.id] })
      if (response.status < 500 && typeof body?.error?.message === 'string') message = body.error.message
      if (response.status < 500 && code !== 'INVITATION_LIMIT_REACHED') retry = null
      else requestId = response.headers.get('X-Request-ID') || null
    } catch {
      // Network failures use the generic message.
    }
    if (mounted.current) setFailures((current) => [...current, { message, requestId, retry }])
  }

  // The list is not refetched while the page stays open, so count the days left when the tooltip opens.
  function showExpiry(badge: HTMLElement, expiresAt: string) {
    badge.dataset.tooltip = expiryLabel(expiresAt, Date.now())
  }

  function openResendDialog(email: string, role: 'admin' | 'developer') {
    // Render the dialog for this invitation before opening it.
    flushSync(() => setResendTarget((target) => ({ email, role, opening: (target?.opening ?? 0) + 1 })))
    if (resendDialog.current) openDialog(resendDialog.current)
  }

  function openInvitationDialog(
    invitation: Invitation,
    setTarget: typeof setRoleTarget,
    dialog: RefObject<HTMLDialogElement | null>,
  ) {
    document.getElementById(`invitation-menu-${invitation.id}`)?.hidePopover()
    flushSync(() => setTarget((target) => ({ invitation, opening: (target?.opening ?? 0) + 1 })))
    if (dialog.current) openDialog(dialog.current)
  }

  function openInviteDialog() {
    if (inviteDialog.current) {
      openDialog(inviteDialog.current)
      inviteDialog.current.querySelector<HTMLInputElement>('input.account-name')?.focus()
    }
  }

  return (
    <SettingsLayout title="People" className="member-page" Icon={Users} heading="Invitations" nav={nav}>
      <div className="account-toolbar">
        <TableSearch label="Search invitations" value={query} onChange={setQuery} />
        {hasActions && <Button variant="primary" onClick={openInviteDialog}>Invite member</Button>}
      </div>
      {/* Always mounted, so the tooltip dismissal attaches before the list loads. */}
      <div ref={tooltipRef} className="invitation-table-region">
        {invitationQuery.isPending ? (
          <>
            <p role="status" className="visually-hidden">Loading invitations...</p>
            <InvitationTableSkeleton />
          </>
        ) : (
          <div className="account-table invitation-table">
            <table>
              <thead>
                <tr>
                  <SortableHeader label="Email" direction={direction} onToggle={() => setDirection(direction === 'ascending' ? 'descending' : 'ascending')} />
                  <th>Status</th>
                  <th>Role</th>
                  {hasActions && <th />}
                </tr>
              </thead>
              <tbody>
                {invitations.map(({ id, email, role, status, expiresAt }) => (
                  <tr key={id}>
                    <td>{email}</td>
                    <td>
                      {status === 'pending'
                        ? <span className="invitation-status invitation-status-pending" tabIndex={0} data-tooltip={expiryLabel(expiresAt, invitationQuery.dataUpdatedAt)} onPointerEnter={(event) => showExpiry(event.currentTarget, expiresAt)} onFocus={(event) => showExpiry(event.currentTarget, expiresAt)}>{statusLabels.pending}</span>
                        : <span className="invitation-status invitation-status-expired">{statusLabels.expired}</span>}
                    </td>
                    <td>{roleLabels[role]}</td>
                    {hasActions && (
                      <td className="account-table-actions">
                        {(owner || role === 'developer') && <MoreMenu id={`invitation-menu-${id}`} label={`More actions for ${email}`}>
                          {owner && status === 'pending' && <button className="account-menu-item" type="button" onClick={() => openInvitationDialog({ id, email, role, status, expiresAt }, setRoleTarget, roleDialog)}>Change role</button>}
                          <button
                            className="account-menu-item"
                            type="button"
                            onClick={() => {
                              document.getElementById(`invitation-menu-${id}`)?.hidePopover()
                              if (status === 'pending') void resendPending(id, email)
                              else if (owner) openResendDialog(email, role)
                              else void renew(email, role)
                            }}
                          >
                            Resend invitation
                          </button>
                          <hr className="account-menu-divider" />
                          <button className="account-menu-item account-menu-sign-out" type="button" onClick={() => openInvitationDialog({ id, email, role, status, expiresAt }, setCancelTarget, cancelDialog)}>{status === 'expired' ? 'Delete invitation' : 'Cancel invitation'}</button>
                        </MoreMenu>}
                      </td>
                    )}
                  </tr>
                ))}
                {invitationQuery.isError && <tr><td className="account-table-empty" colSpan={columnCount} role="alert">Could not load invitations. Refresh the page to try again.</td></tr>}
                {invitationQuery.isSuccess && invitations.length === 0 && (
                  <tr><td className="account-table-empty" colSpan={columnCount}>{search ? `No invitations match “${query.trim()}”` : 'No invitations'}</td></tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
      <InviteMemberDialog ref={inviteDialog} owner={organization?.role === 'owner'} />
      <ResendFailedDialog
        dialogRef={failedDialog}
        message={failure?.message ?? ''}
        requestId={failure?.requestId ?? null}
        onClose={() => setFailures((current) => current.slice(1))}
        onRetry={failure?.retry ?? undefined}
      />
      {resendTarget && (
        <ResendInvitationDialog
          key={`resend-${resendTarget.opening}`}
          dialogRef={resendDialog}
          email={resendTarget.email}
          initialRole={resendTarget.role}
          onResend={(role) => void renew(resendTarget.email, role)}
        />
      )}
      {roleTarget && <ChangeInvitationRoleDialog key={`role-${roleTarget.opening}`} dialogRef={roleDialog} invitation={roleTarget.invitation} />}
      {cancelTarget && <CancelInvitationDialog key={`cancel-${cancelTarget.opening}`}dialogRef={cancelDialog} invitation={cancelTarget.invitation} />}
      <Toast message={sentToast} onDone={dismissToast} />
    </SettingsLayout>
  )
}
