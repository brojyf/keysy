import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { auditLogParams, isValidSearchText, parseFilter, searchSuggestions, validateAuditLogSearch } from '../src/lib/audit-log-search.ts'

test('route search accepts valid text and drops invalid or empty values', () => {
  for (const q of ['', '  ', '\u0001', 'x'.repeat(513), 42, null]) assert.equal(validateAuditLogSearch({ q }).q, undefined)
  assert.equal(validateAuditLogSearch({ q: 'production/api' }).q, 'production/api')
  assert.equal(validateAuditLogSearch({ q: 'x'.repeat(512) }).q, 'x'.repeat(512))
})

process.env.TZ = 'America/Los_Angeles'
const now = new Date('2026-12-01T01:30:00Z')

test('parseFilter reads the three prefixes and ignores free text', () => {
  assert.deepEqual(parseFilter('actor:alex', now), { key: 'actor', value: 'alex' })
  assert.deepEqual(parseFilter(' action:role_changed ', now), { key: 'action', value: 'role_changed' })
  assert.deepEqual(parseFilter('time:7d', now), { key: 'time', value: '7d' })
  assert.deepEqual(parseFilter('time:2026/11/01-2026/11/30', now), { key: 'time', value: '2026/11/01-2026/11/30' })
  assert.equal(parseFilter('alex', now), null)
  assert.equal(parseFilter('alex@acme.dev', now), null)
})

test('parseFilter rejects values the API would reject', () => {
  for (const text of [
    'actor:', 'actor:a\u0007b', `actor:${'a'.repeat(256)}`,
    'action:', 'action:member_removed', 'action:foo',
    'time:', 'time:1h', 'time:2026-11-01', 'time:2026/11/31-2026/12/01', 'time:2026/11/30-2026/11/01', 'time:2026/12/02-2026/12/05',
  ]) assert.equal(parseFilter(text, now), 'invalid', text)
  assert.deepEqual(parseFilter(`actor:${'a'.repeat(255)}`, now), { key: 'actor', value: 'a'.repeat(255) })
})

test('auditLogParams maps chips, free text, and the snapshot', () => {
  const params = auditLogParams([{ key: 'actor', value: 'alex' }, { key: 'action', value: 'removed' }], 'dev@acme.dev', now)
  assert.equal(params.toString(), new URLSearchParams({ actor: 'alex', action: 'member_removed', q: 'dev@acme.dev', to: '2026-12-01T01:30:00.000Z' }).toString())
  assert.equal(auditLogParams([], '', now).toString(), 'to=2026-12-01T01%3A30%3A00.000Z')
})

test('relative times count back from the snapshot', () => {
  const params = auditLogParams([{ key: 'time', value: '24h' }], '', now)
  assert.equal(params.get('from'), '2026-11-30T01:30:00.000Z')
  assert.equal(params.get('to'), '2026-12-01T01:30:00.000Z')
  assert.equal(auditLogParams([{ key: 'time', value: '30d' }], '', now).get('from'), '2026-11-01T01:30:00.000Z')
})

test('date ranges cover whole local days and stop at the snapshot', () => {
  const past = auditLogParams([{ key: 'time', value: '2026/11/01-2026/11/02' }], '', now)
  assert.equal(past.get('from'), '2026-11-01T07:00:00.000Z')
  assert.equal(past.get('to'), '2026-11-03T08:00:00.000Z')
  const current = auditLogParams([{ key: 'time', value: '2026/11/01-2026/11/30' }], '', now)
  assert.equal(current.get('to'), '2026-12-01T01:30:00.000Z')
})

test('suggestions follow the typed text', () => {
  const texts = (input: string) => searchSuggestions(input, now).map(({ text, kind }) => `${kind} ${text}`)
  assert.deepEqual(texts(''), ['key actor:', 'key action:', 'key time:'])
  assert.deepEqual(texts('ac'), ['key actor:', 'key action:'])
  assert.deepEqual(texts('action:r'), ['value action:removed', 'value action:role_changed'])
  assert.deepEqual(texts('time:'), ['value time:24h', 'value time:7d', 'value time:30d', 'template time:2026/11/01-2026/11/30'])
  assert.deepEqual(texts('time:3'), ['value time:30d'])
  assert.deepEqual(texts('actor:'), [])
  assert.deepEqual(texts('alex'), [])
})

test('search text counts code points like the API', () => {
  assert.equal(isValidSearchText('😀'.repeat(512), 512), true)
  assert.equal(isValidSearchText('😀'.repeat(513), 512), false)
})

 test('action filters use the current tokens and descriptions', () => {
  assert.equal(parseFilter('action:joined', now), 'invalid')
  for (const [token, action] of [['added', 'member_joined'], ['secrets', 'secrets_updated'], ['moved', 'secret_moved']]) {
    assert.deepEqual(parseFilter(`action:${token}`, now), { key: 'action', value: token })
    assert.equal(auditLogParams([{ key: 'action', value: token }], '', now).get('action'), action)
  }
  assert.equal(searchSuggestions('action', now)[0].description, 'added, left, removed, role_changed, owner_transferred, secrets, moved')
  assert.equal(searchSuggestions('action:added', now)[0].description, 'Added member')
  assert.equal(searchSuggestions('action:secrets', now)[0].description, 'Updated secrets')
})
