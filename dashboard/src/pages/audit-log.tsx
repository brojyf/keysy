import { ScrollText, Search } from 'lucide-react'
import './audit-log.css'

export default function AuditLogPage() {
  return (
    <div className="account-page audit-log-page">
      <header className="account-page-header">
        <ScrollText size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
        <h1>Audit log</h1>
      </header>
      <div className="account-search audit-log-search">
        <Search size={14} strokeWidth={1.17} absoluteStrokeWidth aria-hidden />
        <input aria-label="Search audit log" placeholder="Search audit log" />
      </div>
      <div className="account-table audit-log-table">
        <table>
          <colgroup>
            <col style={{ width: '12.987%' }} />
            <col style={{ width: '22.634%' }} />
            <col style={{ width: '22.263%' }} />
            <col style={{ width: '42.115%' }} />
          </colgroup>
          <thead><tr><th scope="col">Time</th><th scope="col">Actor</th><th scope="col">Action</th><th scope="col">Details</th></tr></thead>
          <tbody><tr><td className="account-table-empty" colSpan={4}>No records yet.</td></tr></tbody>
        </table>
      </div>
    </div>
  )
}
