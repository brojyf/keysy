import { queryOptions } from '@tanstack/react-query'
import { apiFetch } from './api-client'
import type { Organization } from './organization'

export type SecretFolder = { folder: string; keys: string[] }

export class SecretsForbiddenError extends Error {}

export function parseSecretFolders(value: unknown): SecretFolder[] {
  if (!Array.isArray(value)) throw new Error('Invalid secret folders')
  return value.map((item: unknown) => {
    const entry = (item ?? {}) as Record<string, unknown>
    if (typeof entry.folder !== 'string' || !entry.folder || !Array.isArray(entry.keys) || !entry.keys.every((key) => typeof key === 'string')) throw new Error('Invalid secret folder')
    return { folder: entry.folder, keys: entry.keys as string[] }
  })
}

export function secretFolderQueryOptions(userID: string, organizationID: string, role: Organization['role'] | undefined, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['secret-folders', userID, organizationID, role],
    queryFn: async ({ signal, client }): Promise<SecretFolder[]> => {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/secrets`, { signal })
      signal.throwIfAborted()
      if (response.status === 401) { onSignedOut(); throw new Error('Session expired') }
      if (response.status === 403) throw new SecretsForbiddenError('Secrets forbidden')
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
      if (!response.ok) throw new Error('Secret folders check failed')
      return parseSecretFolders(await response.json())
    },
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    networkMode: 'always',
  })
}

export async function readSecretValue(organizationID: string, folder: string, key: string, signal: AbortSignal): Promise<{ value: string } | 'signed-out' | 'unavailable'> {
  const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/secrets/value?${new URLSearchParams({ folder, key })}`, { signal })
  if (response.status === 401) return 'signed-out'
  if (response.status === 403 || response.status === 404) return 'unavailable'
  if (!response.ok) throw new Error('Secret value check failed')
  const body = await response.json() as { value?: unknown } | null
  if (typeof body?.value !== 'string') throw new Error('Invalid secret value')
  return { value: body.value }
}
