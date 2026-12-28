import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Folder, KeyRound } from 'lucide-react'
import { Fragment, useState, type ReactNode } from 'react'
import { SortableHeader } from './account-table-controls'
import { useCurrentUser } from './current-user'
import { SecretTableSkeleton } from './loading-skeleton'
import MoreMenu from './more-menu'
import SecretTable from './secret-table'
import { buildFolderTree, pathAndAncestors, type FolderNode } from '../lib/folder-tree'
import { organizationPath } from '../lib/organization-route'
import { formatRelativeTime } from '../lib/session-last-used'
import { secretFolderQueryOptions, type SecretFolder } from '../lib/secret-queries'
import { useTooltipDismissal } from '../lib/use-tooltip-dismissal'
import './folder-secrets.css'

export default function FolderSecrets({ folder }: { folder: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization?.id ?? ''
  const tooltipRef = useTooltipDismissal<HTMLDivElement>()
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organizationID, organization?.role, onSignedOut), enabled: !!organization })
  if (folderQuery.isError && !folderQuery.data) return null
  const folders = folderQuery.data
  const holdsFolders = !folder || folders?.some((item) => item.folder.startsWith(`${folder}/`))
  const paths = pathAndAncestors(folder)
  const children = paths.reduce((nodes, path) => nodes.find((node) => node.path === path)?.children ?? [], buildFolderTree((folders ?? []).map((item) => item.folder)))
  const empty = !folder && folders?.length === 0

  const header = (action?: ReactNode, selecting?: boolean, menuItems?: ReactNode) => (
    <header className={`account-page-header${selecting ? ' folder-secrets-selecting' : ''}`}>
      <KeyRound size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
      {!folder && <h1>Secrets</h1>}
      {paths.map((path, i) => {
        const name = path.slice(path.lastIndexOf('/') + 1)
        return (
          <Fragment key={path}>
            <span className="account-page-slash" aria-hidden>/</span>
            {i === paths.length - 1 ? <h1>{name}</h1> : <Link className="folder-secrets-parent" to={organizationPath(organizationID, `/secrets/${path}`)}>{name}</Link>}
          </Fragment>
        )
      })}
      {(action || folder) && <div className="folder-secrets-action">{action}{folder && !selecting && <MoreMenu id="folder-menu" label={`More actions for ${folder}`}>
        {menuItems}
        <Link className="account-menu-item" to="/orgs/$orgId/audit-log" params={{ orgId: organizationID }} search={{ q: folder }} onClick={() => document.getElementById('folder-menu')?.hidePopover()}>Audit log</Link>
      </MoreMenu>}</div>}
    </header>
  )

  return (
    <div ref={tooltipRef} className="account-page folder-secrets">
      {!folders
        ? <>{header()}<SecretTableSkeleton folders={!folder} /></>
        : holdsFolders
          ? (
            <SecretTable key={`${organizationID}/${folder}/path`} folder={folder} keys={[]} header={header} pathFolders={folders} empty={empty}>
              {!empty && <FolderTable key={`${organizationID}/${folder}`} nodes={children} folders={folders} organizationID={organizationID} />}
            </SecretTable>
          )
          : <SecretTable key={`${organizationID}/${folder}`} folder={folder} keys={folders.find((item) => item.folder === folder)?.keys ?? []} details={folders.find((item) => item.folder === folder)?.details} header={header} />}
    </div>
  )
}

function FolderTable({ nodes, folders, organizationID }: { nodes: FolderNode[]; folders: SecretFolder[]; organizationID: string }) {
  const [sort, setSort] = useState<{ column: 'folder' | 'updated'; direction: 'ascending' | 'descending' }>({ column: 'folder', direction: 'ascending' })
  const toggle = (column: 'folder' | 'updated') => setSort((current) => ({
    column,
    direction: current.column === column ? (current.direction === 'ascending' ? 'descending' : 'ascending') : (column === 'folder' ? 'ascending' : 'descending'),
  }))
  const rows = nodes.map(({ name, path }) => {
    const descendants = folders.filter((item) => item.folder === path || item.folder.startsWith(`${path}/`))
    const updatedAt = descendants.reduce((latest, item) => Date.parse(item.updatedAt) > Date.parse(latest) ? item.updatedAt : latest, descendants[0].updatedAt)
    return { name, path, updatedAt, count: descendants.reduce((count, item) => count + item.keys.length, 0) }
  })
  rows.sort((a, b) => {
    const name = a.name < b.name ? -1 : a.name > b.name ? 1 : 0
    if (sort.column === 'folder') return sort.direction === 'ascending' ? name : -name
    const time = Date.parse(a.updatedAt) - Date.parse(b.updatedAt)
    return (sort.direction === 'ascending' ? time : -time) || name
  })
  return <div className="account-table secret-table folder-secrets-table"><table>
    <thead><tr>
      <SortableHeader label="Folder" active={sort.column === 'folder'} direction={sort.column === 'folder' ? sort.direction : 'ascending'} onToggle={() => toggle('folder')} />
      <th>Secrets</th>
      <SortableHeader label="Last updated" active={sort.column === 'updated'} direction={sort.column === 'updated' ? sort.direction : 'descending'} onToggle={() => toggle('updated')} />
    </tr></thead>
    <tbody>{rows.map(({ name, path, updatedAt, count }) => <tr key={path}><td><Link to={organizationPath(organizationID, `/secrets/${path}`)}><Folder size={14} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />{name}</Link></td><td>{count}</td><td><time dateTime={updatedAt} title={new Date(updatedAt).toLocaleString()}>{formatRelativeTime(updatedAt)}</time></td></tr>)}</tbody>
  </table></div>
}
