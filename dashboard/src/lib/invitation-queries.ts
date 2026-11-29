import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from './api-client'

export type Invitation = { id: string; email: string; role: 'admin' | 'developer'; status: 'pending' | 'expired'; expiresAt: string }

export function parseInvitations(value: unknown): Invitation[] {
  if (!Array.isArray(value)) throw new Error('Invalid invitations')
  return value.map((item: unknown) => {
    const invitation = (item ?? {}) as Record<string, unknown>
    if (typeof invitation.id !== 'string' || !invitation.id || typeof invitation.email !== 'string'
      || (invitation.role !== 'admin' && invitation.role !== 'developer')
      || (invitation.status !== 'pending' && invitation.status !== 'expired')
      || typeof invitation.expiresAt !== 'string' || Number.isNaN(Date.parse(invitation.expiresAt))) throw new Error('Invalid invitation')
    return { id: invitation.id, email: invitation.email, role: invitation.role, status: invitation.status, expiresAt: invitation.expiresAt }
  })
}

export function invitationQueryOptions(userID: string, organizationID: string, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['invitations', userID, organizationID],
    queryFn: async ({ signal, client }): Promise<Invitation[]> => {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/invitations`, { signal })
      if (response.status === 401) { onSignedOut(); throw new Error('Session expired') }
      // 404 means the org is gone or the viewer left it; the refreshed org list lets SessionGate show Organization unavailable.
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
      if (!response.ok) throw new Error('Invitations check failed')
      return parseInvitations(await response.json())
    },
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    networkMode: 'always',
  })
}

// 403 and 404 mean the viewer's role or the invitation changed meanwhile. Both refetch the list and
// the org list, and the dialog closes as if the change worked, like removing a member.
function useInvitationChange(userID: string, organizationID: string, onSignedOut: () => void, failure: string, okStatus: number) {
  const queryClient = useQueryClient()
  const { queryKey } = invitationQueryOptions(userID, organizationID, onSignedOut)
  const change = useMutation({
    mutationFn: async ({ id, init }: { id: string; init: RequestInit }) => {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/invitations/${encodeURIComponent(id)}`, init).catch(() => { throw new Error(failure) })
      if (response.status === 401) { onSignedOut(); return }
      if (response.status !== okStatus && response.status !== 403 && response.status !== 404) throw new Error(failure)
      // Only PATCH returns 200 with the changed invitation. Show it at once, so a reopened dialog
      // never starts from the old role while the refetch runs.
      if (response.status === 200) {
        const changed = await response.json().then((body) => parseInvitations([body])[0]).catch(() => null)
        if (changed) queryClient.setQueryData<Invitation[]>(queryKey, (current) => current?.map((invitation) => invitation.id === changed.id ? changed : invitation))
      }
      // Only DELETE returns 204. Remove the row at once, so its menu cannot act on the deleted invitation.
      if (response.status === 204) queryClient.setQueryData<Invitation[]>(queryKey, (current) => current?.filter((invitation) => invitation.id !== id))
      void queryClient.invalidateQueries({ queryKey, exact: true })
      if (response.status !== okStatus) void queryClient.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
    },
    retry: false,
    networkMode: 'always',
  })
  return change.mutateAsync
}

export function useChangeInvitationRole(userID: string, organizationID: string, onSignedOut: () => void) {
  const change = useInvitationChange(userID, organizationID, onSignedOut, 'Could not change the role. Try again.', 200)
  return (id: string, role: Invitation['role']) => change({
    id,
    init: { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ role }) },
  })
}

export function useCancelInvitation(userID: string, organizationID: string, onSignedOut: () => void, status: Invitation['status']) {
  const change = useInvitationChange(userID, organizationID, onSignedOut, `Could not ${status === 'pending' ? 'cancel' : 'delete'} the invitation. Try again.`, 204)
  return (id: string) => change({ id, init: { method: 'DELETE' } })
}
