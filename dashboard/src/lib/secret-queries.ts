import { queryOptions } from '@tanstack/react-query'
import { apiFetch } from './api-client'
import type { Organization } from './organization'
import { RequestError } from './request-error'
import type { SecretChange } from './secret-drafts'

export type SecretDetail = { note?: string; expiresOn?: string }
export type SecretFolder = { folder: string; keys: string[]; updatedAt: string; details?: Record<string, SecretDetail> }

const isDetail = (value: unknown) => {
  const detail = (value ?? {}) as Record<string, unknown>
  return (detail.note === undefined || typeof detail.note === 'string') && (detail.expiresOn === undefined || (typeof detail.expiresOn === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(detail.expiresOn)))
}

export class SecretsForbiddenError extends Error {}

export function parseSecretFolders(value: unknown): SecretFolder[] {
  if (!Array.isArray(value)) throw new Error('Invalid secret folders')
  return value.map((item: unknown) => {
    const entry = (item ?? {}) as Record<string, unknown>
    if (typeof entry.folder !== 'string' || !entry.folder || !Array.isArray(entry.keys) || !entry.keys.every((key) => typeof key === 'string') || typeof entry.updatedAt !== 'string' || Number.isNaN(Date.parse(entry.updatedAt)) || (entry.details !== undefined && !Object.values(Object(entry.details)).every(isDetail))) throw new Error('Invalid secret folder')
    return { folder: entry.folder, keys: entry.keys as string[], updatedAt: entry.updatedAt, ...(entry.details !== undefined && { details: entry.details as Record<string, SecretDetail> }) }
  })
}

export function secretFolderQueryOptions(userID: string, organizationID: string, role: Organization['role'] | undefined, onSignedOut: () => void) {
  return queryOptions({
    queryKey: ['secret-folders', userID, organizationID, role],
    queryFn: async ({ signal, client }): Promise<SecretFolder[]> => {
      const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/secrets`, { signal })
      signal.throwIfAborted()
      if (response.status === 401) { onSignedOut(); throw new RequestError(response) }
      if (response.status === 403) throw new SecretsForbiddenError('Secrets forbidden')
      if (response.status === 404) void client.invalidateQueries({ queryKey: ['organizations', userID], exact: true })
      if (!response.ok) throw new RequestError(response)
      return response.json().then(parseSecretFolders).catch(() => { throw new RequestError(response) })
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

const rejectedMessages: Record<string, string> = {
  SECRETS_FORBIDDEN: 'Only the Owner and Admins can change secrets.',
  SECRET_NOT_FOUND: 'A key that you renamed no longer exists.',
  SECRET_KEY_EXISTS: 'One of these keys already exists.',
  FOLDER_HAS_SUBFOLDERS: 'This folder has subfolders, so it cannot hold secrets.',
  PARENT_HAS_SECRETS: 'A parent folder holds secrets, so it cannot have subfolders.',
}

export async function saveSecrets(organizationID: string, folder: string, changes: SecretChange[]): Promise<'saved' | 'signed-out' | { message: string }> {
  const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/secrets`, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ folder, changes }),
  })
  if (response.status === 204) return 'saved'
  if (response.status === 401) return 'signed-out'
  if (response.status === 413) return { message: 'These changes are too large to save together. Save fewer at a time.' }
  const body = await response.json().catch(() => null) as { error?: { code?: string } } | null
  const message = rejectedMessages[body?.error?.code ?? '']
  if (message) return { message }
  throw new RequestError(response)
}

export async function moveSecrets(organizationID: string, keys: string[], folder: string, toFolder: string): Promise<'moved' | 'signed-out' | { message: string }> {
  const response = await apiFetch(`/v0/orgs/${encodeURIComponent(organizationID)}/secrets/move`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ keys, folder, toFolder }),
  })
  if (response.status === 204) return 'moved'
  if (response.status === 401) return 'signed-out'
  const body = await response.json().catch(() => null) as { error?: { message?: string } } | null
  if (response.status < 500 && body?.error?.message) return { message: body.error.message }
  throw new RequestError(response)
}
