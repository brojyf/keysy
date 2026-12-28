import type { AuditEvent, AuditEventDetails } from './audit-log-queries'

const minute = 60_000
const hour = 60 * minute
const roleLabels: Record<string, string> = { owner: 'Owner', admin: 'Admin', developer: 'Developer' }
const actionLabels: Record<string, string> = {
  member_joined: 'Added member',
  member_left: 'Left',
  member_removed: 'Removed member',
  member_role_changed: 'Changed role',
  owner_transferred: 'Transferred Owner role',
}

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

export function formatEventTimestamp(occurredAt: string) {
  return new Date(occurredAt).toLocaleString('en-US', {
    month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit', timeZoneName: 'short',
  })
}

export function secretChanges(details: AuditEventDetails) {
  const groups = [
    { label: 'Added', keys: [...(details.added ?? [])].sort() },
    { label: 'Updated', keys: [...(details.changed ?? [])].sort() },
    { label: 'Renamed', keys: [...(details.renamed ?? [])].sort((a, b) => a.from < b.from ? -1 : a.from > b.from ? 1 : 0).map(({ from, to }) => `${from} → ${to}`) },
    { label: 'Deleted', keys: [...(details.deleted ?? [])].sort() },
  ].filter((group) => group.keys.length > 0)
  const keyCount = (details.deleted?.length ?? 0) + new Set([
    ...(details.added ?? []), ...(details.changed ?? []), ...(details.renamed ?? []).map(({ to }) => to),
  ]).size
  const renamed = groups.find((group) => group.label === 'Renamed')
  const label = keyCount === 1 ? renamed && details.changed?.length ? 'Updated secret' : `${groups[0].label} secret` : 'Updated secrets'
  const summary = keyCount === 1 ? renamed?.keys[0] ?? groups[0].keys[0] : `${keyCount} changes`
  return { groups, keyCount, label, summary }
}

export function movedSecrets({ keys = [], to }: AuditEventDetails) {
  const sorted = [...keys].sort()
  const keyCount = sorted.length
  const label = keyCount === 1 ? 'Moved secret' : 'Moved secrets'
  const summary = `${keyCount === 1 ? sorted[0] : `${keyCount} secrets`} → ${to}`
  return { groups: [{ label: 'Moved', keys: sorted }], keyCount, label, summary }
}

export function actionLabel(action: string) {
  return actionLabels[action] ?? action
}

export function eventDetails({ action, details }: Pick<AuditEvent, 'action' | 'details'>) {
  if (action === 'owner_transferred') return ''
  const role = details.role ? roleLabels[details.role] ?? details.role : undefined
  return [role && (action === 'member_role_changed' ? `To ${role}` : role), details.accountDeleted && 'Account deleted'].filter(Boolean).join(' · ')
}
