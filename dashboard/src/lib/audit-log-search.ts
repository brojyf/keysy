// Figma Audit log › Search focus and Typing time:. Chips are actor:, action:, and time:; other text is the API's q.
export type AuditFilterKey = 'actor' | 'action' | 'time'
export type AuditFilter = { key: AuditFilterKey; value: string }
export type SearchSuggestion = { text: string; description: string; kind: 'key' | 'value' | 'template' }

export const auditActions = {
  added: 'member_joined',
  left: 'member_left',
  removed: 'member_removed',
  role_changed: 'member_role_changed',
  owner_transferred: 'owner_transferred',
  secrets: 'secrets_updated',
  secrets_read: 'secrets_read',
} as const
type ShortAction = keyof typeof auditActions

const hour = 3_600_000
const relativeTimes = { '24h': 24 * hour, '7d': 7 * 24 * hour, '30d': 30 * 24 * hour } as const
const keyDescriptions: Record<AuditFilterKey, string> = {
  actor: 'Email',
  action: Object.keys(auditActions).join(', '),
  time: 'Last 24h, 7d, 30d, or a date range',
}
const relativeTimeDescriptions = { '24h': 'Last 24 hours', '7d': 'Last 7 days', '30d': 'Last 30 days' }
const actionDescriptions: Record<ShortAction, string> = {
  added: 'Added member', left: 'Left', removed: 'Removed member', role_changed: 'Changed role', owner_transferred: 'Transferred Owner role', secrets: 'Updated secrets', secrets_read: 'Read secrets',
}

// The API accepts 1–255 code points for actor and 1–512 for q, without control characters.
export const maxActorLength = 255
export const maxQueryLength = 512

export function isValidSearchText(value: string, maxLength: number) {
  const length = [...value].length // code points, like the API's utf8.RuneCountInString
  return length >= 1 && length <= maxLength && !/\p{Cc}/u.test(value)
}

function localDate(text: string) {
  const match = /^(\d{4})\/(\d{2})\/(\d{2})$/.exec(text)
  if (!match) return null
  const [year, month, day] = [Number(match[1]), Number(match[2]) - 1, Number(match[3])]
  const date = new Date(year, month, day)
  return date.getFullYear() === year && date.getMonth() === month && date.getDate() === day ? date : null
}

// A date range covers whole local days: from the start of its first day to the start of the day after its last.
function dateRange(value: string) {
  const [start, end, extra] = value.split('-')
  if (extra !== undefined || end === undefined) return null
  const from = localDate(start)
  const last = localDate(end)
  if (!from || !last || last < from) return null
  return { from, to: new Date(last.getFullYear(), last.getMonth(), last.getDate() + 1) }
}

function timeBounds(value: string, snapshot: Date) {
  if (value in relativeTimes) return { from: new Date(snapshot.getTime() - relativeTimes[value as keyof typeof relativeTimes]), to: snapshot }
  const range = dateRange(value)
  return range && { from: range.from, to: range.to < snapshot ? range.to : snapshot }
}

// null means the text is free text; 'invalid' means a prefix with a value the API would reject.
export function parseFilter(text: string, now: Date): AuditFilter | 'invalid' | null {
  const match = /^(actor|action|time):(.*)$/s.exec(text.trim())
  if (!match) return null
  const key = match[1] as AuditFilterKey
  const value = match[2]
  if (key === 'actor') return isValidSearchText(value, maxActorLength) ? { key, value } : 'invalid'
  if (key === 'action') return Object.hasOwn(auditActions, value) ? { key, value } : 'invalid'
  const bounds = timeBounds(value, now)
  return bounds && bounds.from < bounds.to ? { key, value } : 'invalid'
}

// `snapshot` is the paging snapshot taken at each new query: it is always the latest `to`.
export function auditLogParams(filters: AuditFilter[], q: string, snapshot: Date) {
  const params = new URLSearchParams()
  let to = snapshot
  for (const { key, value } of filters) {
    if (key === 'actor') params.set('actor', value)
    if (key === 'action') params.set('action', auditActions[value as ShortAction])
    if (key === 'time') {
      const bounds = timeBounds(value, snapshot)
      if (bounds) {
        params.set('from', bounds.from.toISOString())
        to = bounds.to
      }
    }
  }
  if (q) params.set('q', q)
  params.set('to', to.toISOString())
  return params
}

function formatDate(date: Date) {
  return `${date.getFullYear()}/${String(date.getMonth() + 1).padStart(2, '0')}/${String(date.getDate()).padStart(2, '0')}`
}

export function searchSuggestions(text: string, now: Date): SearchSuggestion[] {
  const value = /^(action|time):(.*)$/s.exec(text)
  if (value?.[1] === 'action') {
    return (Object.keys(actionDescriptions) as ShortAction[]).filter((action) => action.startsWith(value[2]))
      .map((action) => ({ text: `action:${action}`, description: actionDescriptions[action], kind: 'value' }))
  }
  if (value?.[1] === 'time') {
    const range = `${formatDate(new Date(now.getFullYear(), now.getMonth(), 1))}-${formatDate(now)}`
    return [
      ...(Object.keys(relativeTimeDescriptions) as (keyof typeof relativeTimeDescriptions)[])
        .map((time) => ({ text: `time:${time}`, description: relativeTimeDescriptions[time], kind: 'value' as const })),
      { text: `time:${range}`, description: 'Date range', kind: 'template' as const },
    ].filter((suggestion) => suggestion.text.startsWith(text))
  }
  if (text.includes(':')) return []
  return (Object.keys(keyDescriptions) as AuditFilterKey[]).filter((key) => key.startsWith(text))
    .map((key) => ({ text: `${key}:`, description: keyDescriptions[key], kind: 'key' }))
}
