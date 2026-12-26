import { Outlet, useParams } from '@tanstack/react-router'
import FolderSecrets from '../components/folder-secrets'
import FolderSidebar from '../components/folder-sidebar'

export default function SecretsPage() {
  const currentPath = useParams({ strict: false, select: (params) => (params._splat ?? '').replace(/\/+$/, '') })
  return (
    <div className="account">
      <FolderSidebar currentPath={currentPath} />
      {currentPath ? <Outlet /> : <FolderSecrets folder="" />}
    </div>
  )
}
