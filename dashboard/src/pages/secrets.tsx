import { useQuery } from '@tanstack/react-query'
import { Outlet, useParams } from '@tanstack/react-router'
import { useCurrentUser } from '../components/current-user'
import FolderSecrets from '../components/folder-secrets'
import FolderSidebar from '../components/folder-sidebar'
import { secretFolderQueryOptions } from '../lib/secret-queries'

export default function SecretsPage() {
  const currentPath = useParams({ strict: false, select: (params) => (params._splat ?? '').replace(/\/+$/, '') })
  const { user, organization, onSignedOut } = useCurrentUser()
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organization?.id ?? '', organization?.role, onSignedOut), enabled: !!organization })
  const empty = currentPath === '' && folderQuery.isSuccess && folderQuery.data.length === 0
  return (
    <div className="account">
      {!empty && <FolderSidebar currentPath={currentPath} />}
      {currentPath ? <Outlet /> : <FolderSecrets folder="" />}
    </div>
  )
}
