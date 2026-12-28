import type { SecretFolder } from './secret-queries'

export type SecretSearchResult = { type: 'folder' | 'key'; path: string; name: string; parent: string }

export function searchSecrets(folders: SecretFolder[], query: string): SecretSearchResult[] {
  const match = query.trim().toLowerCase()
  if (!match) return []
  const paths = new Set<string>()
  for (const { folder } of folders) {
    const parts = folder.split('/')
    for (let i = 1; i <= parts.length; i++) paths.add(parts.slice(0, i).join('/'))
  }
  const results: SecretSearchResult[] = []
  for (const path of paths) {
    const index = path.lastIndexOf('/')
    const name = path.slice(index + 1)
    if ((match.includes('/') ? path : name).toLowerCase().includes(match)) {
      results.push({ type: 'folder', path, name, parent: index < 0 ? '' : path.slice(0, index) })
    }
  }
  for (const { folder, keys } of folders) {
    for (const key of keys) {
      if (key.toLowerCase().includes(match)) results.push({ type: 'key', path: folder, name: key, parent: folder })
    }
  }
  return results
}
