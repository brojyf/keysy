import { useQuery } from '@tanstack/react-query'
import { Outlet, useParams } from '@tanstack/react-router'
import { KeyRound } from 'lucide-react'
import { useCurrentUser } from '../components/current-user'
import FolderSidebar from '../components/folder-sidebar'
import { secretFolderQueryOptions } from '../lib/secret-queries'
import './secrets.css'

export default function SecretsPage() {
  const currentPath = useParams({ strict: false, select: (params) => (params._splat ?? '').replace(/\/+$/, '') })
  const { user, organization, onSignedOut } = useCurrentUser()
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organization?.id ?? '', organization?.role, onSignedOut), enabled: !!organization })
  return (
    <div className="account">
      {currentPath === '' && folderQuery.isSuccess && folderQuery.data.length === 0 ? (
        <div className="account-page secrets-empty-page">
          <header className="account-page-header">
            <KeyRound size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
            <h1>Secrets</h1>
          </header>
          <div className="secrets-empty">
            <h2>No secrets yet</h2>
            <p>Every secret lives in a folder, such as <code>production/API_KEY</code>.</p>
          </div>
        </div>
      ) : <><FolderSidebar currentPath={currentPath} /><Outlet /></>}
    </div>
  )
}
