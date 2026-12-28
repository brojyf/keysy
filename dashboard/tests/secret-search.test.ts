import assert from 'node:assert/strict'
import { test } from 'node:test'
import { searchSecrets } from '../src/lib/secret-search.ts'

const folders = [
  { folder: 'production/api', keys: ['DATABASE_URL', 'API_KEY'], updatedAt: '2025-01-01T00:00:00Z' },
  { folder: 'staging/api', keys: ['DATABASE_URL'], updatedAt: '2025-01-01T00:00:00Z' },
]

test('matches folder names, parent-only paths, and full paths only when a slash is present', () => {
  assert.deepEqual(searchSecrets(folders, ' PROD '), [{ type: 'folder', path: 'production', name: 'production', parent: '' }])
  assert.deepEqual(searchSecrets(folders, 'DUCTION/API'), [{ type: 'folder', path: 'production/api', name: 'api', parent: 'production' }])
  assert.deepEqual(searchSecrets(folders, 'duction'), [{ type: 'folder', path: 'production', name: 'production', parent: '' }])
})

test('matches keys case insensitively in data order after folders', () => {
  assert.deepEqual(searchSecrets(folders, 'api'), [
    { type: 'folder', path: 'production/api', name: 'api', parent: 'production' },
    { type: 'folder', path: 'staging/api', name: 'api', parent: 'staging' },
    { type: 'key', path: 'production/api', name: 'API_KEY', parent: 'production/api' },
  ])
  assert.equal(searchSecrets(folders, 'missing').length, 0)
  assert.equal(searchSecrets(folders, '  ').length, 0)
})
