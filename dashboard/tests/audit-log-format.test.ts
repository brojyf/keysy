import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { actionLabel, eventDetails, formatEventTime, formatEventTimestamp } from '../src/lib/audit-log-format.ts'

process.env.TZ = 'America/Los_Angeles'
const now = new Date('2026-12-01T01:30:00Z')
const ago = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString()

test('times within a day are relative, older ones are dates', () => {
  assert.equal(formatEventTime(ago(0.5), now), 'Just now')
  assert.equal(formatEventTime(ago(1), now), '1 min ago')
  assert.equal(formatEventTime(ago(2), now), '2 min ago')
  assert.equal(formatEventTime(ago(60), now), '1 hour ago')
  assert.equal(formatEventTime(ago(8 * 60 + 59), now), '8 hours ago')
  assert.equal(formatEventTime(ago(24 * 60), now), 'Nov 29')
  assert.equal(formatEventTime('2025-11-29T20:00:00Z', now), 'Nov 29, 2025')
})

test('the tooltip shows the full local time with the time zone', () => {
  assert.equal(formatEventTimestamp('2026-12-01T00:22:05Z'), 'Nov 30, 2026, 4:22:05 PM PST')
})

test('actions and details follow Audit log', () => {
  const rows = [
    ['owner_transferred', { memberEmail: 'lee@acme.dev' }, 'Transferred Owner role', 'To lee@acme.dev'],
    ['member_removed', { memberEmail: 'dev@acme.dev', role: 'developer' }, 'Removed member', '(Developer) · dev@acme.dev'],
    ['member_left', { role: 'admin' }, 'Left', '(Admin)'],
    ['member_left', { role: 'developer', accountDeleted: true }, 'Left', '(Developer) · Account deleted'],
    ['member_role_changed', { memberEmail: 'jordan@acme.dev', role: 'admin' }, 'Changed role', '(To Admin) · jordan@acme.dev'],
    ['member_joined', { role: 'developer', invitedByEmail: 'alex@acme.dev' }, 'Joined', '(Developer) · Invited by alex@acme.dev'],
    ['member_joined', {}, 'Joined', ''],
  ] as const
  for (const [action, details, label, text] of rows) {
    assert.equal(actionLabel(action), label)
    assert.equal(eventDetails({ action, details }), text)
  }
})
