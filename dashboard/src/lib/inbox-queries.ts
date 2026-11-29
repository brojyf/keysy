import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from './api-client'
import { organizationQueryOptions } from './organization-queries'
import { parseOrganizations, type Organization } from './organization'

export type InboxInvitation = { id: string; orgName: string; role: 'admin' | 'developer'; invitedByEmail: string }
export type InboxItem = { type: 'invitation'; invitation: InboxInvitation }

export function parseInbox(value: unknown): InboxItem[] {
  if (!Array.isArray(value)) throw new Error('Invalid inbox')
  return value.flatMap((item: unknown) => {
    if (!item || typeof item !== 'object' || typeof (item as Record<string, unknown>).type !== 'string') throw new Error('Invalid inbox item')
    const entry = item as Record<string, unknown>
    if (entry.type !== 'invitation') return []
    const invitation = (entry.invitation ?? {}) as Record<string, unknown>
    if (typeof invitation.id !== 'string' || !invitation.id || typeof invitation.orgName !== 'string' || !invitation.orgName
      || typeof invitation.invitedByEmail !== 'string' || !invitation.invitedByEmail
      || (invitation.role !== 'admin' && invitation.role !== 'developer')) throw new Error('Invalid invitation')
    return [{ type: 'invitation' as const, invitation: { id: invitation.id, orgName: invitation.orgName, role: invitation.role, invitedByEmail: invitation.invitedByEmail } }]
  })
}

export function inboxQueryOptions(userID: string, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['inbox', userID],
    queryFn: async ({ signal }): Promise<InboxItem[]> => {
      const response = await apiFetch('/v0/me/inbox', { signal })
      if (response.status === 401) { onSignedOut(); throw new Error('Session expired') }
      if (!response.ok) throw new Error('Inbox check failed')
      return parseInbox(await response.json())
    },
    retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false, networkMode: 'always',
  })
}

const joinFailed = 'Could not join this organization. Try again.'
const invitationInvalid = 'This invitation is no longer valid. Ask the person who invited you to send a new one.'

export function useAcceptInvitation(userID: string, onSignedOut: () => void) {
  const client = useQueryClient()
  const inboxKey = inboxQueryOptions(userID, onSignedOut).queryKey
  const accept = useMutation({
    mutationFn: async (id: string): Promise<Organization | null> => {
      const response = await apiFetch(`/v0/invitations/${encodeURIComponent(id)}/accept`, { method: 'POST' }).catch(() => { throw new Error(joinFailed) })
      if (response.status === 401) { onSignedOut(); return null }
      if (response.status === 404) { void client.invalidateQueries({ queryKey: inboxKey, exact: true }); throw new Error(invitationInvalid) }
      if (response.status !== 200) {
        const body = await response.json().catch(() => null) as { error?: { message?: unknown } } | null
        throw new Error(typeof body?.error?.message === 'string' && body.error.message ? body.error.message : joinFailed)
      }
      return response.json().then((body) => parseOrganizations([body])[0]).catch(() => { throw new Error(joinFailed) })
    },
    onSuccess: (organization) => {
      if (!organization) return
      void client.invalidateQueries({ queryKey: inboxKey, exact: true })
      const options = organizationQueryOptions(userID, undefined, onSignedOut)
      const revalidation = client.invalidateQueries({ queryKey: options.queryKey, exact: true }, { throwOnError: true })
      client.setQueryData<Organization[]>(options.queryKey, (current = []) => current.some((item) => item.id === organization.id) ? current : [...current, organization])
      void revalidation.catch(() => {})
    },
    retry: false, networkMode: 'always',
  })
  return async (id: string) => (await accept.mutateAsync(id))?.id ?? null
}
