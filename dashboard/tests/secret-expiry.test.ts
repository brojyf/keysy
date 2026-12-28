import assert from 'node:assert/strict'
import { test } from 'node:test'
import { formatExpiry } from '../src/lib/secret-expiry.ts'

const now = new Date(2026, 11, 27, 23, 30)

test('a date within 7 days is urgent', () => {
  assert.deepEqual(formatExpiry('2026-12-26', now), { label: 'Expired', urgent: true })
  assert.deepEqual(formatExpiry('2026-12-27', now), { label: 'today', urgent: true })
  assert.deepEqual(formatExpiry('2026-12-28', now), { label: 'in 1 day', urgent: true })
  assert.deepEqual(formatExpiry('2027-01-03', now), { label: 'in 7 days', urgent: true })
  assert.deepEqual(formatExpiry('2027-01-04', now), { label: 'Jan 4, 2027', urgent: false })
})
