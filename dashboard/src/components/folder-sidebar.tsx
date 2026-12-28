import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { useMemo, useState, type CSSProperties, type ReactNode } from 'react'
import { useCurrentUser } from './current-user'
import FolderLink from './folder-link'
import FolderSearch from './folder-search'
import ResizableSidebar from './resizable-sidebar'
import { buildFolderTree, compactSubfolders, pathAndAncestors, type FolderNode } from '../lib/folder-tree'
import { organizationPath } from '../lib/organization-route'
import { secretFolderQueryOptions } from '../lib/secret-queries'
import './folder-sidebar.css'

export default function FolderSidebar({ currentPath }: { currentPath: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization?.id ?? ''
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organizationID, organization?.role, onSignedOut), enabled: !!organization })
  const tree = useMemo(() => compactSubfolders(buildFolderTree((folderQuery.data ?? []).map(({ folder }) => folder))), [folderQuery.data])
  const [expanded, setExpanded] = useState(() => new Set(pathAndAncestors(currentPath)))
  const [expandedFor, setExpandedFor] = useState(currentPath)
  if (expandedFor !== currentPath) {
    setExpandedFor(currentPath)
    setExpanded(new Set([...expanded, ...pathAndAncestors(currentPath)]))
  }
  const toggle = (head: string, path: string) => {
    const next = new Set(expanded)
    const open = next.has(head)
    for (const folder of pathAndAncestors(path).slice(head.split('/').length - 1)) {
      if (open) next.delete(folder)
      else next.add(folder)
    }
    setExpanded(next)
  }

  return (
    <ResizableSidebar>
      <p className="account-sidebar-title">Secrets</p>
      {folderQuery.isPending ? (
        <>
          <p role="status" className="visually-hidden">Loading folders...</p>
          <FolderTreeSkeleton />
        </>
      ) : folderQuery.isError && !folderQuery.data ? (
        null
      ) : (
        <FolderSearch key={organizationID} folders={folderQuery.data} organizationID={organizationID}>
          <nav aria-label="Folders" className="folder-tree-scroll">
            <Link className={currentPath ? 'all-folders' : 'all-folders folder-row-current'} to={organizationPath(organizationID, '/secrets')} activeOptions={{ exact: true }} aria-current={currentPath ? undefined : 'page'}>All folders</Link>
            <FolderList nodes={tree} depth={0} organizationID={organizationID} currentPath={currentPath} expanded={expanded} onToggle={toggle} />
          </nav>
        </FolderSearch>
      )}
    </ResizableSidebar>
  )
}

const maxPinnedLevels = 5

function keepRowInPlace(control: Element) {
  const stuckBy = control.getBoundingClientRect().top - control.closest('li')!.getBoundingClientRect().top
  control.closest('.folder-tree-scroll')!.scrollTop -= stuckBy
}

type FolderListProps = { nodes: FolderNode[]; depth: number; organizationID: string; currentPath: string; expanded: Set<string>; onToggle: (head: string, path: string) => void }

function FolderList({ nodes, depth, ...props }: FolderListProps) {
  const { organizationID, currentPath, expanded, onToggle } = props
  return (
    <ul className="folder-tree" style={depth ? { '--guide-left': `${3 + depth * 12}px` } as CSSProperties : undefined}>
      {nodes.map(({ name, head, path, children }) => {
        const open = children.length > 0 && expanded.has(head)
        const current = path === currentPath
        const passedThrough = currentPath.length >= head.length && path.startsWith(`${currentPath}/`)
        const pinned = open && depth < maxPinnedLevels
        const toggleFrom = (control: Element) => {
          keepRowInPlace(control)
          onToggle(head, path)
        }
        return (
          <li key={head} style={{ '--depth': depth, '--pinned-levels': Math.min(depth, maxPinnedLevels) } as CSSProperties}>
            <div className={pinned ? 'folder-pin' : undefined}>
              <div className={current || passedThrough ? 'folder-row folder-row-current' : 'folder-row'} style={{ paddingLeft: 8 + depth * 12 }}>
                {children.length > 0
                  ? (
                    <button className="folder-toggle" type="button" aria-expanded={open} aria-label={`${open ? 'Collapse' : 'Expand'} ${name}`} onClick={(event) => toggleFrom(event.currentTarget)}>
                      <ChevronRight size={14} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
                    </button>
                  )
                  : <span className="folder-toggle" aria-hidden />}
                <FolderLink to={organizationPath(organizationID, `/secrets/${path}`)} name={name} current={current ? 'page' : passedThrough ? 'location' : undefined}
                  hasSubfolders={children.length > 0} onReselect={current && children.length > 0 ? toggleFrom : undefined} />
              </div>
            </div>
            {pinned && <span className="folder-pin-edge" aria-hidden />}
            {pinned && <span className="folder-pin-cover" aria-hidden />}
            {children.length > 0 && <FolderChildren open={open}><FolderList nodes={children} depth={depth + 1} {...props} /></FolderChildren>}
          </li>
        )
      })}
    </ul>
  )
}

function FolderChildren({ open, children }: { open: boolean; children: ReactNode }) {
  const [mounted, setMounted] = useState(open)
  if (open && !mounted) setMounted(true)
  return (
    <div className={open ? 'folder-children folder-children-open' : 'folder-children'} inert={!open}
      onTransitionEnd={(event) => { if (!open && event.target === event.currentTarget) setMounted(false) }}>
      {mounted && children}
    </div>
  )
}

function FolderTreeSkeleton() {
  return (
    <div className="folder-tree-skeleton" aria-hidden>
      {[54, 32, 78].map((width) => (
        <div key={width} className="folder-tree-skeleton-row">
          <div className="skeleton-bone" style={{ width: 14, height: 14, borderRadius: 4 }} />
          <div className="skeleton-bone" style={{ width, height: 12, borderRadius: 6 }} />
        </div>
      ))}
    </div>
  )
}
