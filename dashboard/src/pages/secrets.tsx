import { Outlet, useParams } from '@tanstack/react-router'
import FolderSidebar from '../components/folder-sidebar'

export default function SecretsPage() {
  const currentPath = useParams({ strict: false, select: (params) => (params._splat ?? '').replace(/\/+$/, '') })
  return (
    <div className="account">
      <FolderSidebar currentPath={currentPath} />
      <Outlet />
    </div>
  )
}
