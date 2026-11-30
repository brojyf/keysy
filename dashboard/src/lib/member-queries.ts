import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from './api-client'
import type { Organization } from './organization'

export type Member = { userId: string; name: string; email: string; role: Organization['role']; deleting: boolean }

export function parseMembers(value: unknown): Member[] {
  if (!Array.isArray(value)) throw new Error('Invalid members')
  return value.map((item: unknown) => {
    const member = (item ?? {}) as Record<string, unknown>
    if (typeof member.userId !== 'string' || !member.userId || typeof member.name !== 'string' || typeof member.email !== 'string'
      || typeof member.deleting !== 'boolean'
      || (member.role !== 'owner' && member.role !== 'admin' && member.role !== 'developer')) throw new Error('Invalid member')
    return { userId: member.userId, name: member.name, email: member.email, role: member.role, deleting: member.deleting }
  })
}

export function useRemoveMember(userID: string, organizationID: string, onSignedOut: () => void) {
  const queryClient = useQueryClient()
  const { queryKey } = memberQueryOptions(userID, organizationID, onSignedOut)
  const remove = useMutation({
    mutationKey: [...queryKey, 'remove'],
    mutationFn: async (member: Member) => {
      const message = `Could not remove ${member.name}. Try again.`
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/members/${encodeURIComponent(member.userId)}`, { method: 'DELETE' }).catch(() => { throw new Error(message) })
      if (response.status === 401) { onSignedOut(); return }
      if (response.status !== 204 && response.status !== 403 && response.status !== 404) throw new Error(message)
      void queryClient.invalidateQueries({ queryKey, exact: true })
      void queryClient.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
    },
    retry: false,
    networkMode: 'always',
  })
  return (member: Member) => remove.mutateAsync(member)
}

export function useChangeMemberRole(userID: string, organizationID: string, onSignedOut: () => void) {
  const queryClient = useQueryClient()
  const { queryKey } = memberQueryOptions(userID, organizationID, onSignedOut)
  const change = useMutation({
    mutationFn: async ({ member, role }: { member: Member; role: 'admin' | 'developer' }) => {
      const message = 'Could not change the role. Try again.'
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/members/${encodeURIComponent(member.userId)}`, {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ role }),
      }).catch(() => { throw new Error(message) })
      if (response.status === 401) { onSignedOut(); return }
      // The member stays in the list with a Deleting badge, so the dialog explains why the role did not change.
      if (response.status === 409) {
        void queryClient.invalidateQueries({ queryKey, exact: true })
        throw new Error(`${member.name}'s account is being deleted. You can only remove them.`)
      }
      if (response.status !== 200 && response.status !== 403 && response.status !== 404) throw new Error(message)
      if (response.status === 200) {
        const changed = await response.json().then((body) => parseMembers([body])[0]).catch(() => null)
        if (changed) queryClient.setQueryData<Member[]>(queryKey, (current) => current?.map((item) => item.userId === changed.userId ? changed : item))
      }
      void queryClient.invalidateQueries({ queryKey, exact: true })
      if (response.status !== 200) void queryClient.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
    },
    retry: false,
    networkMode: 'always',
  })
  return (member: Member, role: 'admin' | 'developer') => change.mutateAsync({ member, role })
}

// The target member is being deleted, so another try fails the same way.
export class MemberDeletingError extends Error {}

export function useTransferOwnership(userID: string, organizationID: string, onSignedOut: () => void) {
  const queryClient = useQueryClient()
  const { queryKey } = memberQueryOptions(userID, organizationID, onSignedOut)
  const transfer = useMutation({
    mutationFn: async (member: Member) => {
      const message = 'Could not transfer ownership. Try again.'
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/transfer-ownership`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ userId: member.userId }),
      }).catch(() => { throw new Error(message) })
      if (response.status === 401) { onSignedOut(); return }
      // The member stays in the list with a Deleting badge, so the dialog explains why ownership did not move.
      if (response.status === 409) {
        void queryClient.invalidateQueries({ queryKey, exact: true })
        throw new MemberDeletingError(`${member.name}'s account is being deleted. You can only remove them.`)
      }
      if (response.status !== 204 && response.status !== 403 && response.status !== 404) throw new Error(message)
      // Both roles are known after a 204, so a failed refetch cannot keep showing the viewer as the Owner.
      if (response.status === 204) {
        queryClient.setQueryData<Member[]>(queryKey, (current) => current?.map((item) =>
          item.userId === member.userId ? { ...item, role: 'owner' } : item.userId === userID ? { ...item, role: 'admin' } : item))
        queryClient.setQueryData<Organization[]>(['organizations', userID], (current) => current?.map((item) =>
          item.id === organizationID ? { ...item, role: 'admin' } : item))
      }
      // The viewer's own role changes, so the org list is stale too.
      void queryClient.invalidateQueries({ queryKey, exact: true })
      void queryClient.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
    },
    retry: false,
    networkMode: 'always',
  })
  return (member: Member) => transfer.mutateAsync(member)
}

export function memberQueryOptions(userID: string, organizationID: string, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['members', userID, organizationID],
    queryFn: async ({ signal, client }): Promise<Member[]> => {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/members`, { signal })
      if (response.status === 401) { onSignedOut(); throw new Error('Session expired') }
      // 404 means the org is gone or the viewer left it; the refreshed org list lets SessionGate show Organization unavailable.
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
      if (!response.ok) throw new Error('Members check failed')
      const members = parseMembers(await response.json())
      // The org list is cached for the session; a role changed since then makes it stale.
      const viewerRole = members.find((member) => member.userId === userID)?.role
      const cachedRole = client.getQueryData<Organization[]>(['organizations', userID])?.find(({ id }) => id === organizationID)?.role
      if (viewerRole && viewerRole !== cachedRole) void client.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
      return members
    },
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    networkMode: 'always',
  })
}
