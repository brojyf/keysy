import { createFileRoute } from '@tanstack/react-router'
import { AuditLogRoute } from '../../../pages/audit-log'
import { validateAuditLogSearch } from '../../../lib/audit-log-search'


export const Route = createFileRoute('/orgs/$orgId/audit-log')({ validateSearch: validateAuditLogSearch, component: AuditLogRoute, head: () => ({ meta: [{ title: 'Audit log | Keysy' }] }) })
