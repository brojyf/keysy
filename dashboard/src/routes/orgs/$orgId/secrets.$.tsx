import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/orgs/$orgId/secrets/$')({ component: () => null })
