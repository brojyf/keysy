import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildFolderTree, compactSubfolders, pathAndAncestors, type FolderNode, completePath, moveTargets } from '../src/lib/folder-tree.ts'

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

const secretFolders = ['ci/github', 'infra/us-east/k8s/api', 'production/api', 'production/web', 'production/worker', 'shared/openai', 'staging/api']
const targetPaths = (query: string) => moveTargets(secretFolders, 'production/api', query).map(({ path }) => path)

test('an empty move search lists the root folders', () => {
  assert.deepEqual(targetPaths(''), ['ci', 'infra', 'production', 'shared', 'staging'])
})

test('a path that ends with a slash lists the direct children', () => {
  assert.deepEqual(targetPaths('production/'), ['production/api', 'production/web', 'production/worker'])
  assert.deepEqual(targetPaths('infra/'), ['infra/us-east'])
})

test('text without a slash matches folder names anywhere', () => {
  assert.deepEqual(targetPaths(' Worker '), ['production/worker'])
  assert.deepEqual(targetPaths('k8'), ['infra/us-east/k8s'])
  assert.deepEqual(targetPaths('prod'), ['production', 'production/api', 'production/web', 'production/worker'])
  assert.deepEqual(targetPaths('nothing'), [])
})

test('text with a slash matches paths', () => {
  assert.deepEqual(targetPaths('ion/w'), ['production/web', 'production/worker'])
})

test('only folders that hold secrets can be chosen, and the current one is marked', () => {
  assert.deepEqual(moveTargets(secretFolders, 'production/api', 'production/'), [
    { path: 'production/api', hasSubfolders: false, current: true },
    { path: 'production/web', hasSubfolders: false, current: false },
    { path: 'production/worker', hasSubfolders: false, current: false },
  ])
  assert.equal(moveTargets(secretFolders, 'production/api', '')[0].hasSubfolders, true)
})

test('an empty folder that has subfolders cannot be chosen', () => {
  const folders = ['production', 'production/api', 'staging']
  assert.deepEqual(moveTargets(folders, 'staging', ''), [
    { path: 'production', hasSubfolders: true, current: false },
    { path: 'staging', hasSubfolders: false, current: true },
  ])
  assert.deepEqual(moveTargets(folders, 'staging', 'production/').map(({ path }) => path), ['production/api'])
  assert.equal(completePath(folders, 'staging', 'production'), '')
})

test('a complete valid path selects that folder, but not the current one', () => {
  assert.equal(completePath(secretFolders, 'production/api', 'Production/Web/'), 'production/web')
  assert.equal(completePath(secretFolders, 'production/api', 'production'), '')
  assert.equal(completePath(secretFolders, 'production/api', 'production/api'), '')
})
