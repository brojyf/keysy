export type FolderNode = { name: string; path: string; children: FolderNode[] }

// GET /v0/orgs/{orgId}/secrets lists only folders that hold secrets, so parent folders come from the paths.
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
        node = { name, path: current, children: [] }
        byPath.set(current, node)
        siblings.push(node)
      }
      siblings = node.children
    }
  }
  sortByName(top)
  return top
}

// Byte order, like the API: `a` before `a-b`, although the path `a-b/x` sorts before `a/y`.
function sortByName(nodes: FolderNode[]) {
  nodes.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))
  for (const node of nodes) sortByName(node.children)
}

// `production/api` → [`production`, `production/api`].
export function pathAndAncestors(path: string): string[] {
  if (!path) return []
  const segments = path.split('/')
  return segments.map((_, i) => segments.slice(0, i + 1).join('/'))
}
