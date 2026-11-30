import { useQuery } from '@tanstack/react-query'
import { Users } from 'lucide-react'
import { useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { SortableHeader, TableSearch } from './account-table-controls'
import Button from './button'
import ChangeMemberRoleDialog from './change-member-role-dialog'
import { useCurrentUser } from './current-user'
import InviteMemberDialog from './invite-member-dialog'
import MoreMenu from './more-menu'
import { MemberTableSkeleton } from './loading-skeleton'
import { usePeopleNav } from './people-nav'
import RemoveMemberDialog from './remove-member-dialog'
import SettingsLayout from './settings-layout'
import TransferOwnershipDialog from './transfer-ownership-dialog'
import { openDialog } from '../lib/dialog-controls'
import { memberQueryOptions, type Member } from '../lib/member-queries'

const roleLabels = { owner: 'Owner', admin: 'Admin', developer: 'Developer' }

// Figma People · Members (Owner, Admin, and Developer views), Members · Deleting member, and More menu · Deleting member.
// An Owner manages everyone but the Owner; an Admin manages Developers.
function canManage(viewerRole: Member['role'] | undefined, memberRole: Member['role']) {
  return (viewerRole === 'owner' && memberRole !== 'owner') || (viewerRole === 'admin' && memberRole === 'developer')
}

// Figma People · Members. The member page comes later.
export default function MemberList() {
  const { user, organization, onSignedOut } = useCurrentUser()
  const memberQuery = useQuery({ ...memberQueryOptions(user.id, organization?.id ?? '', onSignedOut), enabled: !!organization })
  const nav = usePeopleNav('Members')
  const dialog = useRef<HTMLDialogElement>(null)
  const inviteDialog = useRef<HTMLDialogElement>(null)
  const roleDialog = useRef<HTMLDialogElement>(null)
  const transferDialog = useRef<HTMLDialogElement>(null)
  const [removing, setRemoving] = useState<Member>()
  const [transferring, setTransferring] = useState<Member>()
  const [roleTarget, setRoleTarget] = useState<{ member: Member; opening: number } | null>(null)
  const [query, setQuery] = useState('')
  const [direction, setDirection] = useState<'ascending' | 'descending'>('ascending')

  // The member list is newer than the cached org role.
  const viewerRole = (memberQuery.isError ? undefined : memberQuery.data?.find(({ userId }) => userId === user.id)?.role) ?? organization?.role
  const hasActions = viewerRole === 'owner' || viewerRole === 'admin'
  const columnCount = hasActions ? 4 : 3
  const search = query.trim().toLowerCase()
  // A failed refetch keeps the old data; never show it after an error.
  const members = (memberQuery.isError ? [] : memberQuery.data ?? [])
    .filter(({ name, email }) => `${name} ${email}`.toLowerCase().includes(search))
    .sort((a, b) => (direction === 'ascending' ? 1 : -1) * a.name.localeCompare(b.name))

  function requestRemove(member: Member) {
    document.getElementById(`member-menu-${member.userId}`)?.hidePopover()
    // Render the dialog for this target before opening it.
    flushSync(() => setRemoving(member))
    if (dialog.current) openDialog(dialog.current)
  }

  function requestTransfer(member: Member) {
    document.getElementById(`member-menu-${member.userId}`)?.hidePopover()
    flushSync(() => setTransferring(member))
    if (transferDialog.current) openDialog(transferDialog.current)
  }

  function openInviteDialog() {
    if (inviteDialog.current) {
      openDialog(inviteDialog.current)
      inviteDialog.current.querySelector<HTMLInputElement>('input.account-name')?.focus()
    }
  }

  function openRoleDialog(member: Member) {
    document.getElementById(`member-menu-${member.userId}`)?.hidePopover()
    flushSync(() => setRoleTarget((target) => ({ member, opening: (target?.opening ?? 0) + 1 })))
    if (roleDialog.current) openDialog(roleDialog.current)
  }

  return (
    <SettingsLayout title="People" className="member-page" Icon={Users} heading="Members" nav={nav}>
      <div className="account-toolbar">
        <TableSearch label="Search members" value={query} onChange={setQuery} />
        {hasActions && <Button variant="primary" onClick={openInviteDialog}>Invite member</Button>}
      </div>
      {memberQuery.isPending ? (
        <>
          <p role="status" className="visually-hidden">Loading members...</p>
          <MemberTableSkeleton />
        </>
      ) : (
        <div className="account-table member-table">
          <table>
            <thead>
              <tr>
                <SortableHeader label="Name" direction={direction} onToggle={() => setDirection(direction === 'ascending' ? 'descending' : 'ascending')} />
                <th>Email</th>
                <th>Role</th>
                {hasActions && <th />}
              </tr>
            </thead>
            <tbody>
              {members.map(({ userId, name, email, role, deleting }) => (
                <tr key={userId}>
                  <td>{name}{deleting && <span className="member-deleting">Deleting</span>}</td>
                  <td>{email}</td>
                  <td>{roleLabels[role]}</td>
                  {hasActions && (
                    <td className="account-table-actions">
                      {canManage(viewerRole, role) && (
                        <MoreMenu id={`member-menu-${userId}`} label={`More actions for ${name}`}>
                          {!deleting && viewerRole === 'owner' && (
                            <>
                              <button className="account-menu-item" type="button" onClick={() => openRoleDialog({ userId, name, email, role, deleting })}>Change role</button>
                              <button className="account-menu-item" type="button" onClick={() => requestTransfer({ userId, name, email, role, deleting })}>Transfer ownership</button>
                              <hr className="account-menu-divider" />
                            </>
                          )}
                          <button className="account-menu-item account-menu-sign-out" type="button" onClick={() => requestRemove({ userId, name, email, role, deleting })}>Remove</button>
                        </MoreMenu>
                      )}
                    </td>
                  )}
                </tr>
              ))}
              {memberQuery.isError && <tr><td className="account-table-empty" colSpan={columnCount} role="alert">Could not load members. Refresh the page to try again.</td></tr>}
              {memberQuery.isSuccess && members.length === 0 && <tr><td className="account-table-empty" colSpan={columnCount}>{`No members match “${query.trim()}”`}</td></tr>}
            </tbody>
          </table>
        </div>
      )}
      <RemoveMemberDialog ref={dialog} member={removing} />
      <TransferOwnershipDialog ref={transferDialog} member={transferring} />
      <InviteMemberDialog ref={inviteDialog} owner={viewerRole === 'owner'} />
      {roleTarget && <ChangeMemberRoleDialog key={`role-${roleTarget.opening}`} dialogRef={roleDialog} member={roleTarget.member} />}
    </SettingsLayout>
  )
}
