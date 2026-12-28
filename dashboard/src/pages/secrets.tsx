import { useQuery } from '@tanstack/react-query'
import { Outlet, useParams } from '@tanstack/react-router'
import { KeyRound } from 'lucide-react'
import { useCurrentUser } from '../components/current-user'
import FolderSecrets from '../components/folder-secrets'
import FolderSidebar from '../components/folder-sidebar'
import LoadFailed from '../components/load-failed'
import MovedSecretProvider from '../components/moved-secret-provider'
import { secretFolderQueryOptions, SecretsForbiddenError } from '../lib/secret-queries'

export default function SecretsPage() {
  const currentPath = useParams({ strict: false, select: (params) => (params._splat ?? '').replace(/\/+$/, '') })
  const { user, organization, onSignedOut } = useCurrentUser()
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organization?.id ?? '', organization?.role, onSignedOut), enabled: !!organization })
  const empty = currentPath === '' && folderQuery.data?.length === 0
  const forbidden = organization?.role === 'developer' || folderQuery.error instanceof SecretsForbiddenError
  if (forbidden || (folderQuery.isError && !folderQuery.data)) return (
    <div className="account"><div className="account-page folder-secrets">
      <header className="account-page-header"><KeyRound size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden /><h1>Secrets</h1></header>
      {forbidden
        ? <div className="secrets-empty"><h2>No visible secrets in your scope</h2><p>Ask the Owner or an Admin for access.</p></div>
        : <LoadFailed things="secrets" query={folderQuery} />}
    </div></div>
  )
  return (
    <MovedSecretProvider>
      <div className="account">
        {!empty && <FolderSidebar currentPath={currentPath} />}
        {currentPath ? <Outlet /> : <FolderSecrets folder="" />}
      </div>
    </MovedSecretProvider>
  )
}
