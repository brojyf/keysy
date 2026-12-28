export type FolderNode = { name: string; head: string; path: string; children: FolderNode[] }

export function buildFolderTree(paths: string[]): FolderNode[] {
  const top: FolderNode[] = []
  const byPath = new Map<string, FolderNode>()
  for (const path of paths) {
    let siblings = top
    let current = ''
    for (const name of path.split('/')) {
      current = current ? `${current}/${name}` : name
      let node = byPath.get(current)
      if (!node) {
        node = { name, head: current, path: current, children: [] }
        byPath.set(current, node)
        siblings.push(node)
      }
      siblings = node.children
    }
  }
  sortByName(top)
  return top
}

export function compactSubfolders(top: FolderNode[]): FolderNode[] {
  return top.map((node) => ({ ...node, children: node.children.map(compact) }))
}

function compact(node: FolderNode): FolderNode {
  let { name, path, children } = node
  while (children.length === 1) {
    const [child] = children
    name = `${name}/${child.name}`
    path = child.path
    children = child.children
  }
  return { name, head: node.head, path, children: children.map(compact) }
}

function sortByName(nodes: FolderNode[]) {
  nodes.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))
  for (const node of nodes) sortByName(node.children)
}

export function pathAndAncestors(path: string): string[] {
  if (!path) return []
  const segments = path.split('/')
  return segments.map((_, i) => segments.slice(0, i + 1).join('/'))
}

export type MoveTarget = { path: string; hasSubfolders: boolean; current: boolean }

const withoutTrailingSlash = (query: string) => query.trim().toLowerCase().replace(/\/$/, '')

const holdsSubfolders = (folders: string[], path: string) => folders.some((other) => other.startsWith(`${path}/`))

export function completePath(folders: string[], current: string, query: string): string {
  const path = withoutTrailingSlash(query)
  return path !== current && folders.includes(path) && !holdsSubfolders(folders, path) ? path : ''
}

export function moveTargets(folders: string[], current: string, query: string): MoveTarget[] {
  const paths = [...new Set(folders.flatMap(pathAndAncestors))].sort()
  const text = query.trim().toLowerCase()
  const full = withoutTrailingSlash(query)
  const matches = (path: string) => {
    if (!text) return !path.includes('/')
    if (folders.includes(full) && !holdsSubfolders(folders, full)) return path.includes(full)
    if (text.endsWith('/')) return path.startsWith(text) && !path.slice(text.length).includes('/')
    if (text.includes('/')) return path.includes(text)
    return path.slice(path.lastIndexOf('/') + 1).includes(text) || path.split('/')[0].includes(text)
  }
  return paths.filter(matches).map((path) => ({ path, hasSubfolders: holdsSubfolders(folders, path), current: path === current }))
}

export function mergedPaths(head: string, path: string): string[] {
  return pathAndAncestors(path).slice(head.split('/').length - 1)
}

export function isExpanded({ head, path }: FolderNode, expanded: Set<string>): boolean {
  return mergedPaths(head, path).every((folder) => expanded.has(folder))
}

export function pathsToOpen(tree: FolderNode[], currentPath: string): string[] {
  const row = parentRows(tree).find(({ head, path }) => mergedPaths(head, path).includes(currentPath))
  return pathAndAncestors(row?.path ?? currentPath)
}

export function expandNewlyMerged(previousTree: FolderNode[], tree: FolderNode[], expanded: Set<string>): Set<string> {
  const known = new Set(parentRows(previousTree).flatMap(({ head, path }) => mergedPaths(head, path)))
  const next = new Set(expanded)
  for (const { head, path } of parentRows(tree)) {
    const folders = mergedPaths(head, path)
    if (expanded.has(head) && folders.every((folder) => expanded.has(folder) || !known.has(folder))) folders.forEach((folder) => next.add(folder))
  }
  return next
}

function parentRows(nodes: FolderNode[]): FolderNode[] {
  return nodes.flatMap((node) => node.children.length > 0 ? [node, ...parentRows(node.children)] : [])
}
