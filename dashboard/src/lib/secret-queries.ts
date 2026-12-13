import { queryOptions } from '@tanstack/react-query'
import { apiFetch } from './api-client'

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

// One request lists the whole org: the sidebar needs the full tree.
export function secretFolderQueryOptions(userID: string, organizationID: string, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['secret-folders', userID, organizationID],
    queryFn: async ({ signal, client }): Promise<SecretFolder[]> => {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/secrets`, { signal })
      if (response.status === 401) { onSignedOut(); throw new Error('Session expired') }
      // Developers get access through services, which do not exist yet.
      if (response.status === 403) throw new SecretsForbiddenError('Secrets forbidden')
      // 404 means the org is gone or the viewer left it; the refreshed org list lets SessionGate show Organization unavailable.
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
