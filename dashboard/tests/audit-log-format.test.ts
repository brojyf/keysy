import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import type { AuditEventDetails } from '../src/lib/audit-log-queries.ts'
import { actionLabel, eventDetails, secretChanges, formatEventTime, formatEventTimestamp, movedSecrets } from '../src/lib/audit-log-format.ts'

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
    ['owner_transferred', {}, 'Transferred Owner role', ''],
    ['member_removed', { role: 'developer' }, 'Removed member', 'Developer'],
    ['member_left', { role: 'admin' }, 'Left', 'Admin'],
    ['member_left', { role: 'developer', accountDeleted: true }, 'Left', 'Developer · Account deleted'],
    ['member_role_changed', { role: 'admin' }, 'Changed role', 'To Admin'],
    ['member_joined', { role: 'developer' }, 'Added member', 'Developer'],
  ] as const
  for (const [action, details, label, text] of rows) {
    assert.equal(actionLabel(action), label)
    assert.equal(eventDetails({ action, details }), text)
  }
})

test('secret actions, summaries and groups use sorted key names', () => {
  const cases: [AuditEventDetails, string, string][] = [
    [{ added: ['A'] }, 'Added secret', 'A'],
    [{ changed: ['B'] }, 'Updated secret', 'B'],
    [{ renamed: [{ from: 'A', to: 'B' }] }, 'Renamed secret', 'A → B'],
    [{ deleted: ['C'] }, 'Deleted secret', 'C'],
  ]
  for (const [details, label, text] of cases) {
    assert.equal(secretChanges(details).label, label)
    assert.equal(secretChanges(details).summary, text)
  }
  const details = { added: ['Z', 'A'], changed: ['B'], renamed: [{ from: 'Y', to: '2' }, { from: 'X', to: '1' }], deleted: ['C'] }
  assert.equal(secretChanges(details).summary, '6 changes')
  assert.deepEqual(secretChanges(details).groups, [
    { label: 'Added', keys: ['A', 'Z'] }, { label: 'Updated', keys: ['B'] },
    { label: 'Renamed', keys: ['X → 1', 'Y → 2'] }, { label: 'Deleted', keys: ['C'] },
  ])
})

test('rename and value change count as one affected secret', () => {
  const result = secretChanges({ renamed: [{ from: 'OLD', to: 'NEW' }], changed: ['NEW'] })
  assert.equal(result.keyCount, 1)
  assert.equal(result.label, 'Updated secret')
  assert.equal(result.summary, 'OLD → NEW')
})

test('rename and value change with a deletion count affected secrets', () => {
  const result = secretChanges({ renamed: [{ from: 'OLD', to: 'NEW' }], changed: ['NEW'], deleted: ['B'] })
  assert.equal(result.keyCount, 2)
  assert.equal(result.label, 'Updated secrets')
  assert.equal(result.summary, '2 changes')
  assert.deepEqual(result.groups, [
    { label: 'Updated', keys: ['NEW'] }, { label: 'Renamed', keys: ['OLD → NEW'] }, { label: 'Deleted', keys: ['B'] },
  ])
})

test('moved secrets show the keys and the destination folder', () => {
  const one = movedSecrets({ keys: ['API_KEY'], to: 'production/worker' })
  assert.deepEqual([one.label, one.summary], ['Moved secret', 'API_KEY → production/worker'])
  const two = movedSecrets({ keys: ['B', 'A'], to: 'web' })
  assert.deepEqual([two.label, two.summary, two.groups], ['Moved secrets', '2 secrets → web', [{ label: 'Moved', keys: ['A', 'B'] }]])
})
