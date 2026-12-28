import { useQuery } from '@tanstack/react-query'
import { useSearch } from '@tanstack/react-router'
import { ChevronDown, ChevronUp, ChevronLeft, ChevronRight, RefreshCw, ScrollText } from 'lucide-react'
import { useState } from 'react'
import AuditLogSearch from '../components/audit-log-search'
import { useCurrentUser } from '../components/current-user'
import IconButton from '../components/icon-button'
import { AuditLogTableSkeleton } from '../components/loading-skeleton'
import { actionLabel, eventDetails, formatEventTime, formatEventTimestamp, secretChanges } from '../lib/audit-log-format'
import { auditLogQueryOptions, type AuditEvent } from '../lib/audit-log-queries'
import { auditLogParams, type AuditFilter } from '../lib/audit-log-search'
import { useTooltipDismissal } from '../lib/use-tooltip-dismissal'
import './audit-log.css'

export function AuditLogRoute() {
  const { q } = useSearch({ strict: false })
  return <AuditLogPage initialQ={q} />
}

export default function AuditLogPage({ initialQ: q }: { initialQ?: string }) {
  const { organization } = useCurrentUser()
  return <AuditLogContent key={JSON.stringify([organization?.id, q])} initialQ={q ?? ''} />
}

function AuditLogContent({ initialQ }: { initialQ: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const [search, setSearch] = useState<{ filters: AuditFilter[]; q: string; snapshot: Date }>(() => ({ filters: [], q: initialQ, snapshot: new Date() }))
  const [stack, setStack] = useState<(string | undefined)[]>([undefined])
  const page = stack.length - 1
  const params = auditLogParams(search.filters, search.q, search.snapshot).toString()
  const query = useQuery({ ...auditLogQueryOptions(user.id, organization?.id ?? '', params, stack[page], onSignedOut), enabled: !!organization })
  const tooltipRef = useTooltipDismissal<HTMLDivElement>()
  const result = query.isError ? undefined : query.data
  const nextCursor = result?.nextCursor
  const label = result && (result.totalCapped
    ? nextCursor ? `${page + 1} of ${Math.max(10, page + 1)}+` : `${page + 1} of ${page + 1}`
    : `${page + 1} of ${Math.max(1, Math.ceil(result.total / 10))}`)

  function onSearch(filters: AuditFilter[], q: string) {
    setSearch({ filters, q, snapshot: new Date() })
    setStack([undefined])
  }

  return (
    <div className="account-page audit-log-page">
      <header className="account-page-header">
        <ScrollText size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
        <h1>Audit log</h1>
      </header>
      <AuditLogSearch filters={search.filters} q={search.q} onSearch={onSearch} />
      <div ref={tooltipRef} className="audit-log-table-region">
        {query.isPending ? (
          <>
            <p role="status" className="visually-hidden">Loading audit log...</p>
            <AuditLogTableSkeleton />
          </>
        ) : (
          <div className="account-table audit-log-table">
            <table>
              <colgroup>
                <col style={{ width: '11.727%' }} />
                <col style={{ width: '20.256%' }} />
                <col style={{ width: '19.190%' }} />
                <col style={{ width: '18.124%' }} />
                <col style={{ width: '30.703%' }} />
              </colgroup>
              <thead><tr><th scope="col">Time</th><th scope="col">Actor</th><th scope="col">Action</th><th scope="col">Target</th><th scope="col">Details</th></tr></thead>
              <tbody>
                {result?.events.map((event) => <AuditLogRow key={`${params}:${page}:${event.id}`} event={event} now={new Date()} />)}
                {query.isError && (
                  <tr><td className="account-table-empty" colSpan={5} role="alert">
                    <span className="audit-log-error">
                      Could not load the audit log.
                      <IconButton shape="square" aria-label="Retry" disabled={query.isFetching} onClick={() => void query.refetch()}><RefreshCw size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden /></IconButton>
                    </span>
                  </td></tr>
                )}
                {query.isSuccess && result?.events.length === 0 && <tr><td className="account-table-empty" colSpan={5}>{search.filters.length || search.q ? 'No records match your search.' : 'No records yet.'}</td></tr>}
              </tbody>
            </table>
          </div>
        )}
      </div>
      {(page > 0 || (result && nextCursor !== null)) && (
        <div className="audit-log-pagination">
          <IconButton shape="square" aria-label="Previous page" disabled={page === 0} onClick={() => setStack((current) => current.slice(0, -1))}><ChevronLeft size={16} strokeWidth={2} absoluteStrokeWidth aria-hidden /></IconButton>
          {label && <span>{label}</span>}
          <IconButton shape="square" aria-label="Next page" disabled={!nextCursor || query.isPlaceholderData} onClick={() => { if (nextCursor) setStack((current) => [...current, nextCursor]) }}><ChevronRight size={16} strokeWidth={2} absoluteStrokeWidth aria-hidden /></IconButton>
        </div>
      )}
    </div>
  )
}

function AuditLogRow({ event, now }: { event: AuditEvent; now: Date }) {
  const [expanded, setExpanded] = useState(false)
  const secrets = event.action === 'secrets_updated' ? secretChanges(event.details) : null
  const expandable = (secrets?.keyCount ?? 0) >= 2
  const toggle = () => setExpanded((current) => !current)
  return (
    <tr className={expandable ? `audit-log-expandable${expanded ? ' audit-log-expanded' : ''}` : undefined} onClick={expandable ? toggle : undefined}>
      <td><span className="audit-log-time" tabIndex={0} data-tooltip={formatEventTimestamp(event.occurredAt)}>{formatEventTime(event.occurredAt, now)}</span></td>
      <td>{event.actorEmail}</td>
      <td>{secrets?.label ?? actionLabel(event.action)}</td>
      <td className={event.action === 'secrets_updated' && event.target !== null ? 'audit-log-code' : undefined}>{event.target ?? '-'}</td>
      <td>
        {expandable ? <>
          <div className="audit-log-summary">
            {secrets?.summary}
            <button type="button" aria-expanded={expanded} aria-label={expanded ? 'Hide changes' : 'Show changes'} onClick={(click) => { click.stopPropagation(); toggle() }}>
              {expanded ? <ChevronUp size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden /> : <ChevronDown size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />}
            </button>
          </div>
          {expanded && secrets?.groups.map((group) => <div className="audit-log-secret-group" key={group.label}>
            <span>{group.label}</span><div>{group.keys.map((key, index) => <div className="audit-log-secret-key" key={index}>{key}</div>)}</div>
          </div>)}
        </> : <span className={secrets?.keyCount === 1 ? 'audit-log-single-secret' : undefined}>{secrets ? secrets.summary : eventDetails(event)}</span>}
      </td>
    </tr>
  )
}
