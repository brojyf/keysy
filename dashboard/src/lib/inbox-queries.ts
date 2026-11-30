import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from './api-client'
import { organizationQueryOptions } from './organization-queries'
import { parseOrganizations, type Organization } from './organization'

export type InboxInvitation = { id: string; orgName: string; role: 'admin' | 'developer'; invitedByEmail: string }
export type InboxItem = { type: 'invitation'; invitation: InboxInvitation }

export function parseInvitation(value: unknown): InboxInvitation {
  const invitation = (value ?? {}) as Record<string, unknown>
  if (typeof invitation.id !== 'string' || !invitation.id || typeof invitation.orgName !== 'string' || !invitation.orgName
    || typeof invitation.invitedByEmail !== 'string' || !invitation.invitedByEmail
    || (invitation.role !== 'admin' && invitation.role !== 'developer')) throw new Error('Invalid invitation')
  return { id: invitation.id, orgName: invitation.orgName, role: invitation.role, invitedByEmail: invitation.invitedByEmail }
}

export function parseInbox(value: unknown): InboxItem[] {
  if (!Array.isArray(value)) throw new Error('Invalid inbox')
  return value.flatMap((item: unknown) => {
    if (!item || typeof item !== 'object' || typeof (item as Record<string, unknown>).type !== 'string') throw new Error('Invalid inbox item')
    const entry = item as Record<string, unknown>
    if (entry.type !== 'invitation') return []
    return [{ type: 'invitation' as const, invitation: parseInvitation(entry.invitation) }]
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

export function useAcceptInvitation(userID: string, onSignedOut: () => void) {
  const client = useQueryClient()
  const inbox = { queryKey: inboxQueryOptions(userID, onSignedOut).queryKey, exact: true }
  const organizations = { queryKey: organizationQueryOptions(userID, undefined, onSignedOut).queryKey, exact: true }

  function refreshAfterUncertainAccept() {
    void client.invalidateQueries(inbox)
    void client.invalidateQueries(organizations)
  }

  const accept = useMutation({
    mutationFn: async (id: string): Promise<Organization | null> => {
      const response = await apiFetch(`/v0/invitations/${encodeURIComponent(id)}/accept`, { method: 'POST' }).catch((cause: unknown) => {
        refreshAfterUncertainAccept()
        throw new Error(joinFailed, { cause })
      })
      if (response.status === 401) { onSignedOut(); return null }
      if (response.status === 404 || response.status >= 500) refreshAfterUncertainAccept()
      if (response.status === 404) throw new Error('This invitation is no longer available.')
      if (response.status !== 200) {
        const body = await response.json().catch(() => null) as { error?: { message?: unknown } } | null
        throw new Error(typeof body?.error?.message === 'string' && body.error.message ? body.error.message : joinFailed)
      }
      return response.json().then((body) => parseOrganizations([body])[0]).catch((cause: unknown) => {
        refreshAfterUncertainAccept()
        throw new Error(joinFailed, { cause })
      })
    },
    onSuccess: (organization, invitationID) => {
      if (!organization) return
      client.setQueryData(inbox.queryKey, (current) => current?.filter(({ invitation }) => invitation.id !== invitationID))
      void client.invalidateQueries(inbox)
      const revalidation = client.invalidateQueries(organizations, { throwOnError: true })
      client.setQueryData(organizations.queryKey, (current = []) => current.some((item) => item.id === organization.id) ? current : [...current, organization])
      void revalidation.catch(() => {})
    },
    retry: false, networkMode: 'always',
  })
  return async (id: string) => (await accept.mutateAsync(id))?.id ?? null
}
