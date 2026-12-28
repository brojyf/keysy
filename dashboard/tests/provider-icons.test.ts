import assert from 'node:assert/strict'
import { test } from 'node:test'
import { providerIcon } from '../src/lib/provider-icons.ts'

test('provider icons match key words and the database URL', () => {
  assert.equal(providerIcon('OPENAI_API_KEY')?.name, 'openai')
  assert.equal(providerIcon('DATABASE_URL')?.name, 'postgresql')
  assert.equal(providerIcon('UNKNOWN_KEY'), undefined)
})
