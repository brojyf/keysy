import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildFolderTree, pathAndAncestors, type FolderNode } from '../src/lib/folder-tree.ts'

const outline = (nodes: FolderNode[]): unknown[] => nodes.map(({ name, path, children }) => children.length ? [name, path, outline(children)] : [name, path])

test('parent folders come from the paths, and each folder appears once', () => {
  assert.deepEqual(outline(buildFolderTree(['production/api', 'production/shared/resend', 'staging'])), [
    ['production', 'production', [
      ['api', 'production/api'],
      ['shared', 'production/shared', [['resend', 'production/shared/resend']]],
    ]],
    ['staging', 'staging'],
  ])
})

test('siblings sort by name in byte order', () => {
  assert.deepEqual(outline(buildFolderTree(['a-b/x', 'a/y', '9'])), [
    ['9', '9'],
    ['a', 'a', [['y', 'a/y']]],
    ['a-b', 'a-b', [['x', 'a-b/x']]],
  ])
})

test('an org without secrets has no folders', () => {
  assert.deepEqual(buildFolderTree([]), [])
})

test('the current path expands itself and every ancestor', () => {
  assert.deepEqual(pathAndAncestors('production/shared/resend'), ['production', 'production/shared', 'production/shared/resend'])
  assert.deepEqual(pathAndAncestors(''), [])
})
