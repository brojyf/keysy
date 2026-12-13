import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useMemo, useState, type CSSProperties, type ReactNode } from 'react'
import { useCurrentUser } from './current-user'
import FolderLink from './folder-link'
import ResizableSidebar from './resizable-sidebar'
import { buildFolderTree, pathAndAncestors, type FolderNode } from '../lib/folder-tree'
import { organizationPath } from '../lib/organization-route'
import { secretFolderQueryOptions, SecretsForbiddenError } from '../lib/secret-queries'
import './folder-sidebar.css'

// Figma Secrets · Browse: the folder tree has no root row; top-level folders start at depth 0.
export default function FolderSidebar({ currentPath }: { currentPath: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization?.id ?? ''
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organizationID, organization?.role, onSignedOut), enabled: !!organization })
  const tree = useMemo(() => buildFolderTree((folderQuery.data ?? []).map(({ folder }) => folder)), [folderQuery.data])
  const [expanded, setExpanded] = useState(() => new Set(pathAndAncestors(currentPath)))
  const [expandedFor, setExpandedFor] = useState(currentPath)
  // Opening a folder, from the tree or a link, expands it and its parents; collapsed siblings stay collapsed.
  if (expandedFor !== currentPath) {
    setExpandedFor(currentPath)
    setExpanded(new Set([...expanded, ...pathAndAncestors(currentPath)]))
  }
  const toggle = (path: string) => {
    const next = new Set(expanded)
    if (!next.delete(path)) next.add(path)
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
      ) : folderQuery.isError ? (
        <p className="folder-tree-message" role="alert">
          {folderQuery.error instanceof SecretsForbiddenError ? 'Only the Owner and Admins can see secrets.' : 'Could not load folders. Refresh the page to try again.'}
        </p>
      ) : (
        <nav aria-label="Folders" className="folder-tree-scroll">
          <FolderList nodes={tree} depth={0} organizationID={organizationID} currentPath={currentPath} expanded={expanded} onToggle={toggle} />
        </nav>
      )}
    </ResizableSidebar>
  )
}

type FolderListProps = { nodes: FolderNode[]; depth: number; organizationID: string; currentPath: string; expanded: Set<string>; onToggle: (path: string) => void }

function FolderList({ nodes, depth, ...props }: FolderListProps) {
  const { organizationID, currentPath, expanded, onToggle } = props
  return (
    <ul className="folder-tree" style={depth ? { '--guide-left': `${3 + depth * 12}px` } as CSSProperties : undefined}>
      {nodes.map(({ name, path, children }) => {
        const open = children.length > 0 && expanded.has(path)
        const current = path === currentPath
        return (
          <li key={path}>
            <div className={current ? 'folder-row folder-row-current' : 'folder-row'} style={{ paddingLeft: 8 + depth * 12 }}>
              {children.length > 0
                ? (
                  <button className="folder-toggle" type="button" aria-expanded={open} aria-label={`${open ? 'Collapse' : 'Expand'} ${name}`} onClick={() => onToggle(path)}>
                    <ChevronRight size={14} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
                  </button>
                )
                : <span className="folder-toggle" aria-hidden />}
              {/* The open folder has nowhere to navigate, so its name closes or opens it. */}
              <FolderLink to={organizationPath(organizationID, `/secrets/${path}`)} name={name} current={current} hasSubfolders={children.length > 0}
                onReselect={current && children.length > 0 ? () => onToggle(path) : undefined} />
            </div>
            {children.length > 0 && <FolderChildren open={open}><FolderList nodes={children} depth={depth + 1} {...props} /></FolderChildren>}
          </li>
        )
      })}
    </ul>
  )
}

// The rows stay mounted while they animate closed, then leave so they do not keep the tree wide.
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
