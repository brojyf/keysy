import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Folder, KeyRound } from 'lucide-react'
import { Fragment, type ReactNode } from 'react'
import { useCurrentUser } from './current-user'
import { SecretTableSkeleton } from './loading-skeleton'
import MoreMenu from './more-menu'
import SecretTable from './secret-table'
import { buildFolderTree, pathAndAncestors } from '../lib/folder-tree'
import { organizationPath } from '../lib/organization-route'
import { formatRelativeTime } from '../lib/session-last-used'
import { secretFolderQueryOptions } from '../lib/secret-queries'
import './folder-secrets.css'

export default function FolderSecrets({ folder }: { folder: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization?.id ?? ''
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organizationID, organization?.role, onSignedOut), enabled: !!organization })
  if (folderQuery.isError && !folderQuery.data) return null
  const folders = folderQuery.data
  const holdsFolders = !folder || folders?.some((item) => item.folder.startsWith(`${folder}/`))
  const paths = pathAndAncestors(folder)
  const children = paths.reduce((nodes, path) => nodes.find((node) => node.path === path)?.children ?? [], buildFolderTree((folders ?? []).map((item) => item.folder)))
  const empty = !folder && folders?.length === 0

  const header = (action?: ReactNode) => (
    <header className="account-page-header">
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
      {(action || folder) && <div className="folder-secrets-action">{action}{folder && <MoreMenu id="folder-menu" label={`More actions for ${folder}`}>
        <Link className="account-menu-item" to="/orgs/$orgId/audit-log" params={{ orgId: organizationID }} search={{ q: folder }} onClick={() => document.getElementById('folder-menu')?.hidePopover()}>Audit log</Link>
      </MoreMenu>}</div>}
    </header>
  )

  return (
    <div className="account-page folder-secrets">
      {!folders
        ? <>{header()}<SecretTableSkeleton folders={!folder} /></>
        : holdsFolders
          ? (
            <SecretTable key={`${organizationID}/${folder}/path`} folder={folder} keys={[]} header={header} pathFolders={folders} empty={empty}>
              {!empty && <div className="account-table secret-table folder-secrets-table"><table>
                <thead><tr><th>Folder</th><th>Secrets</th><th>Last updated</th></tr></thead>
                <tbody>{children.map(({ name, path }) => {
                  const descendants = folders.filter((item) => item.folder === path || item.folder.startsWith(`${path}/`))
                  const updatedAt = descendants.reduce((latest, item) => Date.parse(item.updatedAt) > Date.parse(latest) ? item.updatedAt : latest, descendants[0].updatedAt)
                  return <tr key={path}><td><Link to={organizationPath(organizationID, `/secrets/${path}`)}><Folder size={14} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />{name}</Link></td><td>{descendants.reduce((count, item) => count + item.keys.length, 0)}</td><td><time dateTime={updatedAt} title={new Date(updatedAt).toLocaleString()}>{formatRelativeTime(updatedAt)}</time></td></tr>
                })}</tbody>
              </table></div>}
            </SecretTable>
          )
          : <SecretTable key={`${organizationID}/${folder}`} folder={folder} keys={folders.find((item) => item.folder === folder)?.keys ?? []} header={header} />}
    </div>
  )
}
