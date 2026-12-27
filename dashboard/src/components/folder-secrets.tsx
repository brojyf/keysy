import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { KeyRound } from 'lucide-react'
import { Fragment, useRef, type ReactNode } from 'react'
import Button from './button'
import ChooseFolderDialog from './choose-folder-dialog'
import { useCurrentUser } from './current-user'
import { SecretTableSkeleton } from './loading-skeleton'
import SecretTable from './secret-table'
import { openDialog } from '../lib/dialog-controls'
import { buildFolderTree, pathAndAncestors } from '../lib/folder-tree'
import { organizationPath } from '../lib/organization-route'
import { secretFolderQueryOptions } from '../lib/secret-queries'
import './folder-secrets.css'

export default function FolderSecrets({ folder }: { folder: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization?.id ?? ''
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organizationID, organization?.role, onSignedOut), enabled: !!organization })
  const chooseFolder = useRef<HTMLDialogElement>(null)
  if (folderQuery.isError) return null
  const folders = folderQuery.data
  const holdsFolders = !folder || folders?.some((item) => item.folder.startsWith(`${folder}/`))
  const paths = pathAndAncestors(folder)
  const children = paths.reduce((nodes, path) => nodes.find((node) => node.path === path)?.children ?? [], buildFolderTree((folders ?? []).map((item) => item.folder)))
  const empty = !folder && folders?.length === 0
  const create = <Button variant="primary" onClick={() => { if (chooseFolder.current) openDialog(chooseFolder.current) }}>Create secret</Button>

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
      {action && <div className="folder-secrets-action">{action}</div>}
    </header>
  )

  return (
    <div className="account-page folder-secrets">
      {!folders
        ? <>{header()}<SecretTableSkeleton /></>
        : holdsFolders
          ? (
            <>
              {header(empty ? undefined : create)}
              {empty ? <div className="secrets-empty"><h2>No secrets yet</h2>{create}</div> : (
                <div className="account-table secret-table folder-secrets-table"><table>
                  <thead><tr><th>Folder</th></tr></thead>
                  <tbody>{children.map(({ name, path }) => <tr key={path}><td><Link to={organizationPath(organizationID, `/secrets/${path}`)}>{name}/</Link></td></tr>)}</tbody>
                </table></div>
              )}
              <ChooseFolderDialog key={folder} ref={chooseFolder} parent={folder} folders={folders} />
            </>
          )
          : <SecretTable key={`${organizationID}/${folder}`} folder={folder} keys={folders.find((item) => item.folder === folder)?.keys ?? []} header={header} />}
    </div>
  )
}
