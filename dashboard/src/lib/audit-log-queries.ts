import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { apiFetch } from './api-client'

export type AuditEvent = {
  id: string
  occurredAt: string
  action: string
  actorEmail: string
  target: string | null
  details: AuditEventDetails
}
export type AuditEventDetails = { role?: string; accountDeleted?: boolean; added?: string[]; changed?: string[]; renamed?: { from: string; to: string }[]; deleted?: string[] }
export type AuditLogPage = { events: AuditEvent[]; total: number; totalCapped: boolean; nextCursor: string | null }

const optionalString = (value: unknown) => value === undefined || typeof value === 'string'
const optionalStrings = (value: unknown) => value === undefined || (Array.isArray(value) && value.every((key) => typeof key === 'string'))
const optionalRenames = (value: unknown) => value === undefined || (Array.isArray(value) && value.every((entry) => entry !== null && typeof entry === 'object' && typeof entry.from === 'string' && typeof entry.to === 'string'))

function parseEvent(item: unknown): AuditEvent {
  const event = (item ?? {}) as Record<string, unknown>
  const details = (event.details ?? {}) as Record<string, unknown>
  if (typeof event.id !== 'string' || typeof event.occurredAt !== 'string' || Number.isNaN(Date.parse(event.occurredAt))
    || typeof event.action !== 'string' || typeof event.actorEmail !== 'string' || typeof event.details !== 'object' || event.details === null
    || (event.target !== null && typeof event.target !== 'string') || Array.isArray(event.details)
    || !optionalString(details.role) || !optionalStrings(details.added) || !optionalStrings(details.changed) || !optionalStrings(details.deleted) || !optionalRenames(details.renamed)
    || (details.accountDeleted !== undefined && typeof details.accountDeleted !== 'boolean')) throw new Error('Invalid audit event')
  return {
    id: event.id,
    occurredAt: event.occurredAt,
    action: event.action,
    actorEmail: event.actorEmail,
    target: event.target as string | null,
    details: {
      role: details.role as string | undefined,
      added: details.added as string[] | undefined,
      changed: details.changed as string[] | undefined,
      renamed: details.renamed as AuditEventDetails['renamed'],
      deleted: details.deleted as string[] | undefined,
      accountDeleted: details.accountDeleted as boolean | undefined,
    },
  }
}

export function parseAuditLogPage(value: unknown): AuditLogPage {
  const page = (value ?? {}) as Record<string, unknown>
  if (!Array.isArray(page.events) || !Number.isInteger(page.total) || typeof page.totalCapped !== 'boolean'
    || (page.nextCursor !== null && typeof page.nextCursor !== 'string')) throw new Error('Invalid audit log page')
  return { events: page.events.map(parseEvent), total: page.total as number, totalCapped: page.totalCapped, nextCursor: page.nextCursor }
}

// `params` carries the search and the `to` snapshot; `after` is the cursor of the page before this one.
export function auditLogQueryOptions(userID: string, organizationID: string, params: string, after: string | undefined, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['audit-log', userID, organizationID, params, after ?? null],
    queryFn: async ({ signal, client }): Promise<AuditLogPage> => {
      const search = new URLSearchParams(params)
      if (after) search.set('after', after)
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/audit-log?${search}`, { signal })
      if (response.status === 401) { onSignedOut(); throw new Error('Session expired') }
      // 404 means the org is gone or the viewer left it; the refreshed org list lets SessionGate show Organization unavailable.
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
      if (!response.ok) throw new Error('Audit log check failed')
      return parseAuditLogPage(await response.json())
    },
    // Keep the current rows while the next page or search loads, so the table does not flash.
    placeholderData: keepPreviousData,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    networkMode: 'always',
  })
}
