import { useQuery } from '@tanstack/react-query'
import { Inbox } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ToggleEvent } from 'react'
import { openDialog } from '../lib/dialog-controls'
import { inboxQueryOptions, type InboxInvitation } from '../lib/inbox-queries'
import { useCurrentUser } from './current-user'
import IconButton from './icon-button'
import JoinInvitationDialog from './join-invitation-dialog'

export default function InboxMenu() {
  const { user, onSignedOut } = useCurrentUser()
  const inbox = useQuery(inboxQueryOptions(user.id, onSignedOut))
  const menuID = useId()
  const menu = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const dialog = useRef<HTMLDialogElement>(null)
  const [invitation, setInvitation] = useState<InboxInvitation | null>(null)
  useEffect(() => { if (invitation && dialog.current) openDialog(dialog.current) }, [invitation])
  const count = inbox.isError || inbox.isPending ? 0 : inbox.data?.length ?? 0

  function placeMenu(event: ToggleEvent<HTMLDivElement>) {
    if (event.newState !== 'open' || !trigger.current) return
    const rect = trigger.current.getBoundingClientRect()
    event.currentTarget.style.setProperty('--inbox-menu-top', `${rect.bottom + 8}px`)
    event.currentTarget.style.right = `${window.innerWidth - rect.right}px`
    void inbox.refetch()
  }

  return <>
    <IconButton ref={trigger} aria-label={count ? `Inbox, ${count} pending` : 'Inbox'} data-tooltip="Inbox" popoverTarget={menuID}>
      <Inbox size={15} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
      {count > 0 && <span className="inbox-badge" aria-hidden>{count > 9 ? '9+' : count}</span>}
    </IconButton>
    <div id={menuID} ref={menu} className="account-menu inbox-menu" popover="auto" onBeforeToggle={placeMenu}>
      <div className="inbox-menu-label">Inbox</div>
      {!inbox.isPending && <hr className="account-menu-divider" />}
      <div className="inbox-menu-list">
        {inbox.isPending ? null : inbox.isError ? <div className="inbox-menu-message">Couldn't load your inbox.</div> : inbox.data?.length === 0 ? <div className="inbox-menu-message">No pending items</div> : inbox.data?.map(({ invitation: item }, index) => <div className="inbox-menu-entry" key={item.id}>
          {index > 0 && <hr className="account-menu-divider" />}
          <button type="button" className="account-menu-item inbox-menu-item" onClick={() => { menu.current?.hidePopover(); setInvitation(item) }}>
            <span>Join {item.orgName}</span>
            <span>{item.invitedByEmail} invited you as {item.role === 'admin' ? 'an Admin' : 'a Developer'}</span>
          </button>
        </div>)}
      </div>
    </div>
    {invitation && <JoinInvitationDialog dialogRef={dialog} invitation={invitation} onClose={() => setInvitation(null)} />}
  </>
}
