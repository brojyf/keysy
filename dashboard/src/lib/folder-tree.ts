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

export function mergedPaths(head: string, path: string): string[] {
  return pathAndAncestors(path).slice(head.split('/').length - 1)
}

export function openPaths(nodes: FolderNode[], expanded: Set<string>): string[] {
  return nodes.flatMap(({ head, path, children }) => [
    ...(children.length > 0 && expanded.has(head) ? mergedPaths(head, path) : []),
    ...openPaths(children, expanded),
  ])
}
