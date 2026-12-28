import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildFolderTree, compactSubfolders, pathAndAncestors, type FolderNode } from '../src/lib/folder-tree.ts'

const outline = (nodes: FolderNode[]): unknown[] => nodes.map(({ name, path, children }) => children.length ? [name, path, outline(children)] : [name, path])
const heads = (nodes: FolderNode[]): string[] => nodes.flatMap(({ head, children }) => [head, ...heads(children)])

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

test('a chain of single child folders becomes one row that keeps both ends', () => {
  const tree = compactSubfolders(buildFolderTree(['infra/us-east/k8s/api', 'infra/us-east/k8s/auth']))
  assert.deepEqual(outline(tree), [
    ['infra', 'infra', [
      ['us-east/k8s', 'infra/us-east/k8s', [['api', 'infra/us-east/k8s/api'], ['auth', 'infra/us-east/k8s/auth']]],
    ]],
  ])
  assert.deepEqual(heads(tree), ['infra', 'infra/us-east', 'infra/us-east/k8s/api', 'infra/us-east/k8s/auth'])
})

test('a chain can end in a leaf folder, and a top-level folder is never merged', () => {
  assert.deepEqual(outline(compactSubfolders(buildFolderTree(['a/b/c/d']))), [['a', 'a', [['b/c/d', 'a/b/c/d']]]])
  assert.deepEqual(outline(compactSubfolders(buildFolderTree(['a/b']))), [['a', 'a', [['b', 'a/b']]]])
})

test('siblings prevent a merge, and merged rows keep the order of their first folder', () => {
  assert.deepEqual(outline(compactSubfolders(buildFolderTree(['top/b/x', 'top/a-b', 'top/a/z/q']))), [
    ['top', 'top', [
      ['a/z/q', 'top/a/z/q'],
      ['a-b', 'top/a-b'],
      ['b/x', 'top/b/x'],
    ]],
  ])
})

test('an org without secrets has no folders', () => {
  assert.deepEqual(buildFolderTree([]), [])
})

test('the current path expands itself and every ancestor', () => {
  assert.deepEqual(pathAndAncestors('production/shared/resend'), ['production', 'production/shared', 'production/shared/resend'])
  assert.deepEqual(pathAndAncestors(''), [])
})
