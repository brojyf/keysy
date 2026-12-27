import { useQuery } from '@tanstack/react-query'
import { Outlet, useParams } from '@tanstack/react-router'
import { KeyRound } from 'lucide-react'
import { useCurrentUser } from '../components/current-user'
import FolderSecrets from '../components/folder-secrets'
import FolderSidebar from '../components/folder-sidebar'
import { secretFolderQueryOptions, SecretsForbiddenError } from '../lib/secret-queries'

export default function SecretsPage() {
  const currentPath = useParams({ strict: false, select: (params) => (params._splat ?? '').replace(/\/+$/, '') })
  const { user, organization, onSignedOut } = useCurrentUser()
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organization?.id ?? '', organization?.role, onSignedOut), enabled: !!organization })
  const empty = currentPath === '' && folderQuery.isSuccess && folderQuery.data.length === 0
  const forbidden = organization?.role === 'developer' || folderQuery.error instanceof SecretsForbiddenError
  if (forbidden || folderQuery.isError) return (
    <div className="account"><div className="account-page folder-secrets">
      <header className="account-page-header"><KeyRound size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden /><h1>Secrets</h1></header>
      <div className="secrets-empty" role={forbidden ? undefined : 'alert'}><h2>{forbidden ? "You can't view secrets" : 'Could not load secrets'}</h2><p>{forbidden ? 'Only the Owner and Admins can see secrets.' : 'Refresh the page to try again.'}</p></div>
    </div></div>
  )
  return (
    <div className="account">
      {!empty && <FolderSidebar currentPath={currentPath} />}
      {currentPath ? <Outlet /> : <FolderSecrets folder="" />}
    </div>
  )
}
