import { createFileRoute } from '@tanstack/react-router'

// The folder page is not built yet; the Secrets layout shows the folder sidebar.
export const Route = createFileRoute('/orgs/$orgId/secrets/$')({ component: () => null })
