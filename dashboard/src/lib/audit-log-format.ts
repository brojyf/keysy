import type { AuditEvent } from './audit-log-queries'

const minute = 60_000
const hour = 60 * minute
const roleLabels: Record<string, string> = { owner: 'Owner', admin: 'Admin', developer: 'Developer' }
const actionLabels: Record<string, string> = {
  member_joined: 'Joined',
  member_left: 'Left',
  member_removed: 'Removed member',
  member_role_changed: 'Changed role',
  owner_transferred: 'Transferred Owner role',
}

// Figma Audit log: relative within a day, then a short date; the year shows only for other years.
export function formatEventTime(occurredAt: string, now: Date) {
  const time = new Date(occurredAt)
  const elapsed = now.getTime() - time.getTime()
  if (elapsed < minute) return 'Just now'
  if (elapsed < hour) return `${Math.floor(elapsed / minute)} min ago`
  if (elapsed < 24 * hour) {
    const hours = Math.floor(elapsed / hour)
    return hours === 1 ? '1 hour ago' : `${hours} hours ago`
  }
  const sameYear = time.getFullYear() === now.getFullYear()
  return time.toLocaleDateString('en-US', sameYear ? { month: 'short', day: 'numeric' } : { month: 'short', day: 'numeric', year: 'numeric' })
}

// Figma Audit log › Time tooltip: the full local time and its zone.
export function formatEventTimestamp(occurredAt: string) {
  return new Date(occurredAt).toLocaleString('en-US', {
    month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit', timeZoneName: 'short',
  })
}

export function actionLabel(action: string) {
  return actionLabels[action] ?? action
}

// One line, parts joined by " · ", the role in parentheses first.
export function eventDetails({ action, details }: Pick<AuditEvent, 'action' | 'details'>) {
  const role = details.role ? roleLabels[details.role] ?? details.role : undefined
  const parts = action === 'owner_transferred'
    ? [details.memberEmail && `To ${details.memberEmail}`]
    : [
        role && (action === 'member_role_changed' ? `(To ${role})` : `(${role})`),
        details.memberEmail,
        details.invitedByEmail && `Invited by ${details.invitedByEmail}`,
        details.accountDeleted && 'Account deleted',
      ]
  return parts.filter(Boolean).join(' · ')
}
