import { createFileRoute } from '@tanstack/react-router'
import FolderSecrets from '../../../components/folder-secrets'

export const Route = createFileRoute('/orgs/$orgId/secrets/$')({ component: FolderPage })

function FolderPage() {
  const folder = Route.useParams({ select: ({ _splat }) => (_splat ?? '').replace(/\/+$/, '') })
  return folder ? <FolderSecrets folder={folder} /> : null
}
