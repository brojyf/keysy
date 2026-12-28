import type { SecretDetail, SecretFolder } from './secret-queries'

export type SecretDraft = { id: string; key: string; value: string; note?: string; original?: { key: string; value: string }; unread?: true }
export type SecretChange = { key: string; newKey?: string; value?: string; note?: string; delete?: true }

const folderPattern = /^[a-z0-9_-]{1,64}(\/[a-z0-9_-]{1,64})*$/
const keyPattern = /^[A-Z_][A-Z0-9_]{0,63}$/
const maxFolderLength = 512
const maxValueBytes = 64 * 1024

export function isChanged({ key, value, note, original }: SecretDraft): boolean {
  return original ? key !== original.key || value !== original.value : key !== '' || value !== '' || !!note
}

export function draftIssue(draft: SecretDraft, drafts: SecretDraft[], keys: string[]): string | null {
  const { id, key, value, original } = draft
  if (!isChanged(draft)) return null
  if (!key) return 'Enter a key.'
  if (!keyPattern.test(key)) return 'Use up to 64 characters: A-Z, 0-9, and _. Do not start with a digit.'
  if ((key !== original?.key && keys.includes(key)) || drafts.some((other) => other.id !== id && other.key === key)) return 'This key already exists.'
  if (new TextEncoder().encode(value).length > maxValueBytes) return 'A value can have at most 64 KB.'
  return null
}

export function toChanges(drafts: SecretDraft[]): SecretChange[] {
  return drafts.filter(isChanged).map(({ key, value, note, original }) => original
    ? { key: original.key, ...(key !== original.key && { newKey: key }), ...(value !== original.value && { value }) }
    : { key, value, ...(note && { note }) })
}

export function applyChanges(folders: SecretFolder[], folder: string, changes: SecretChange[]): SecretFolder[] {
  if (!changes.length) return folders
  const removed = new Set(changes.filter((change) => change.newKey || change.delete).map(({ key }) => key))
  const existing = folders.find((item) => item.folder === folder)
  const current = existing?.keys ?? []
  const keys = [...new Set([...current.filter((key) => !removed.has(key)), ...changes.filter((change) => !change.delete).map(({ key, newKey }) => newKey ?? key)])].sort()
  const details = applyDetails(existing?.details ?? {}, changes)
  return [...folders.filter((item) => item.folder !== folder), ...(existing || keys.length ? [{ folder, keys, updatedAt: new Date().toISOString(), ...(details && { details }) }] : [])]
}

function applyDetails(details: Record<string, SecretDetail>, changes: SecretChange[]) {
  const next = new Map(Object.entries(details))
  for (const { key, delete: deleted } of changes) if (deleted) next.delete(key)
  for (const { key, newKey, note, delete: deleted } of changes) {
    if (deleted) continue
    const detail = { ...next.get(key), ...(note !== undefined && { note }) }
    if (!detail.note) delete detail.note
    next.delete(key)
    if (detail.note || detail.expiresOn) next.set(newKey ?? key, detail)
  }
  return next.size ? Object.fromEntries(next) : undefined
}

export function applyMove(folders: SecretFolder[], keys: string[], from: string, to: string): SecretFolder[] {
  const details = folders.find((item) => item.folder === from)?.details ?? {}
  const carried = Object.fromEntries(Object.entries(details).filter(([key]) => keys.includes(key)))
  const moved = applyChanges(applyChanges(folders, from, keys.map((key) => ({ key, delete: true }))), to, keys.map((key) => ({ key, value: '' })))
  return Object.keys(carried).length ? moved.map((item) => item.folder === to ? { ...item, details: { ...item.details, ...carried } } : item) : moved
}

export function folderIssue(path: string, folders: SecretFolder[]): string | null {
  if (!folderPattern.test(path) || path.length > maxFolderLength) return 'Use a-z, 0-9, _, and - in folder names, with / between them.'
  if (folders.some(({ folder }) => folder.startsWith(`${path}/`))) return 'This folder has subfolders, so it cannot hold secrets.'
  const parent = folders.find(({ folder, keys }) => keys.length && path.startsWith(`${folder}/`))
  return parent ? `${parent.folder} holds secrets, so it cannot have subfolders.` : null
}
