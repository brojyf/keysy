import assert from 'node:assert/strict'
import { test } from 'node:test'
import { applyChanges, applyMove, draftIssue, folderIssue, isChanged, toChanges } from '../src/lib/secret-drafts.ts'
import type { SecretFolder } from '../src/lib/secret-queries.ts'

const created = (id: string, key: string, value = 'v') => ({ id, key, value })
const edited = (from: string, key: string, value = 'old') => ({ id: `edit-${from}`, key, value, original: { key: from, value: 'old' } })

test('blank new rows and untouched edits are not changes', () => {
  const drafts = [created('1', '', ''), edited('A', 'A'), created('2', 'B', ''), edited('C', 'D'), edited('E', 'E', ''), edited('F', 'G', 'new')]
  assert.deepEqual(drafts.map(isChanged), [false, false, true, true, true, true])
  assert.deepEqual(toChanges(drafts), [{ key: 'B', value: '' }, { key: 'C', newKey: 'D' }, { key: 'E', value: '' }, { key: 'F', newKey: 'G', value: 'new' }])
})

test('keys follow the api rules and stay unique', () => {
  const issue = (draft: ReturnType<typeof created>, others: ReturnType<typeof created>[] = []) => draftIssue(draft, [draft, ...others], ['A', 'B'])
  for (const key of ['NEW', '_X1', 'K'.repeat(64)]) assert.equal(issue(created('1', key)), null, key)
  for (const key of ['lower', '1A', 'A-B', 'A B', 'K'.repeat(65)]) assert.match(issue(created('1', key)) ?? '', /^Use up to 64/, key)
  assert.equal(issue(created('1', '')), 'Enter a key.')
  assert.equal(issue(created('1', 'A')), 'This key already exists.')
  assert.equal(issue(edited('A', 'B')), 'This key already exists.')
  assert.equal(issue(edited('A', 'A', 'new')), null)
  assert.equal(issue(created('1', 'X'), [created('2', 'X')]), 'This key already exists.')
  assert.equal(issue(edited('A', 'X'), [edited('B', 'A')]), null)
})

test('values are limited by bytes, not characters', () => {
  const issue = (value: string) => draftIssue(created('1', 'X', value), [], [])
  assert.equal(issue('a'.repeat(65536)), null)
  assert.equal(issue('é'.repeat(32769)), 'A value can have at most 64 KB.')
})

test('saved changes update the cached folder list', () => {
  const folders = [{ folder: 'api', keys: ['A', 'B'], updatedAt: '2025-01-01T00:00:00Z' }, { folder: 'web', keys: ['C'], updatedAt: '2025-01-01T00:00:00Z' }]
  const changed = applyChanges(folders, 'api', [{ key: 'A', newKey: 'Z' }, { key: 'M', value: '1' }, { key: 'B', value: '2' }])
  assert.deepEqual(changed.map(({ folder, keys }) => ({ folder, keys })), [{ folder: 'web', keys: ['C'] }, { folder: 'api', keys: ['B', 'M', 'Z'] }])
  assert.deepEqual(applyChanges(folders, 'api', [{ key: 'A', delete: true }])[1].keys, ['B'])
  assert.deepEqual(applyChanges(folders, 'web', [{ key: 'C', delete: true }])[1].keys, [])
  assert.deepEqual(applyChanges(folders, 'none', [{ key: 'C', delete: true }]), folders)
  assert.deepEqual(applyChanges([], 'new', [{ key: 'A', value: '1' }])[0].keys, ['A'])
})

test('saved changes update the cached folder timestamp', () => {
  const folders = [{ folder: 'api', keys: ['A', 'B'], updatedAt: '2025-01-01T00:00:00Z' }]
  const before = Date.now()
  const result = applyChanges(folders, 'api', [{ key: 'A', value: 'new' }])
  assert.ok(Date.parse(result[0].updatedAt) >= before)
  assert.deepEqual(result[0].keys, ['A', 'B'])
  assert.deepEqual(applyChanges(folders, 'api', []), folders)
  assert.deepEqual(applyChanges(folders, 'api', [{ key: 'A', delete: true }, { key: 'B', delete: true }])[0].keys, [])
})

test('an empty folder can get subfolders', () => {
  assert.equal(folderIssue('production/v2', [{ folder: 'production', keys: [], updatedAt: '2025-01-01T00:00:00Z' }]), null)
})

test('a folder holds secrets or subfolders, not both', () => {
  const folders = [{ folder: 'production/api', keys: ['A'], updatedAt: '2025-01-01T00:00:00Z' }]
  for (const path of ['production/api', 'production/web', 'production/api-2', 'staging']) assert.equal(folderIssue(path, folders), null, path)
  assert.equal(folderIssue('production', folders), 'This folder has subfolders, so it cannot hold secrets.')
  assert.equal(folderIssue('production/api/v2', folders), 'production/api holds secrets, so it cannot have subfolders.')
  for (const path of ['', '/a', 'a/', 'a//b', 'A', 'a b', 'a'.repeat(65), Array(9).fill('a'.repeat(60)).join('/')]) assert.match(folderIssue(path, folders) ?? '', /^Use a-z/, path)
})

test('a move takes the key from one folder and adds it to another', () => {
  const folders = [{ folder: 'api', keys: ['A'], updatedAt: '2025-01-01T00:00:00Z' }, { folder: 'web', keys: ['B'], updatedAt: '2025-01-01T00:00:00Z' }]
  const moved = applyMove(folders, ['A'], 'api', 'web')
  assert.deepEqual(moved.map(({ folder, keys }) => [folder, keys]), [['api', []], ['web', ['A', 'B']]])
  assert.deepEqual(applyMove(moved, ['A'], 'web', 'api').map(({ folder, keys }) => [folder, keys]).sort(), [['api', ['A']], ['web', ['B']]])
})

test('a move takes the note and expiry with the key', () => {
  const detail = { note: 'a', expiresOn: '2027-01-02' }
  const folders: SecretFolder[] = [{ folder: 'api', keys: ['A', 'B'], updatedAt: '2025-01-01T00:00:00Z', details: { A: detail, B: { note: 'b' } } }, { folder: 'web', keys: ['C'], updatedAt: '2025-01-01T00:00:00Z', details: { C: { note: 'c' } } }]
  const moved = applyMove(folders, ['A'], 'api', 'web')
  assert.deepEqual(moved.map(({ folder, details }) => [folder, details]), [['api', { B: { note: 'b' } }], ['web', { C: { note: 'c' }, A: detail }]])
})

test('saved changes move and clear the cached notes', () => {
  const folders = [{ folder: 'api', keys: ['A', 'B'], updatedAt: '2025-01-01T00:00:00Z', details: { A: { note: 'a', expiresOn: '2027-01-02' }, B: { note: 'b' } } }]
  assert.deepEqual(applyChanges(folders, 'api', [{ key: 'A', newKey: 'B' }, { key: 'B', delete: true }])[0].details, { B: { note: 'a', expiresOn: '2027-01-02' } })
  assert.deepEqual(applyChanges(folders, 'api', [{ key: 'B', note: '' }, { key: 'A', note: 'z' }])[0].details, { A: { note: 'z', expiresOn: '2027-01-02' } })
})
