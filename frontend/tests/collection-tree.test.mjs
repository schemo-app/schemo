import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const { findCollection, findNode, requestCount, requestIds, trailOf, walkTree } = await load('/src/lib/collectionTree.ts')
const { collectionPlaces } = await load('/src/lib/collectionPlaces.ts')

// Go sends null for an empty list, which every walk meets.
const tree = [
  {
    id: 'shop', name: 'Shop', items: [{ id: 'list', name: 'List' }], children: [
      { id: 'admin', name: 'Admin', items: [{ id: 'drop', name: 'Drop' }, { id: 'add', name: 'Add' }], children: [
        { id: 'deep', name: 'Deep', items: [{ id: 'one', name: 'One' }], children: null },
      ] },
      { id: 'empty', name: 'Empty', items: null, children: null },
    ],
  },
  { id: 'other', name: 'Other', items: [], children: [] },
]

test('a walk meets a collection before what it holds, with the ones above it', () => {
  assert.deepEqual(
    Array.from(walkTree(tree), ({ collection, ancestors }) => [...ancestors, collection].map(({ id }) => id).join('/')),
    ['shop', 'shop/admin', 'shop/admin/deep', 'shop/empty', 'other']
  )
  assert.deepEqual([...walkTree(null)], [])
})

test('a request and a collection are found with the path to them', () => {
  assert.equal(findCollection(tree, 'deep').name, 'Deep')
  assert.equal(findCollection(tree, 'one'), null)
  assert.equal(findNode(tree, 'one').name, 'One')
  assert.equal(findNode(tree, 'deep'), null)
  assert.equal(findNode(tree, null), null)

  const request = trailOf(tree, 'one')
  assert.deepEqual(request.ancestors.map(({ id }) => id), ['shop', 'admin', 'deep'])
  assert.equal(request.collection, null)
  const folder = trailOf(tree, 'admin')
  assert.deepEqual(folder.ancestors.map(({ id }) => id), ['shop'])
  assert.equal(folder.node, null)
})

test('requests are counted and listed over the whole subtree', () => {
  assert.equal(requestCount(tree[0]), 4)
  assert.equal(requestCount(tree[1]), 0)
  assert.deepEqual([...requestIds(tree[0].children)], ['drop', 'add', 'one'])
})

test('a place names its path and counts its own requests only', () => {
  assert.deepEqual(collectionPlaces(tree).slice(0, 3), [
    { id: 'shop', path: ['Shop'], requests: 1 },
    { id: 'admin', path: ['Shop', 'Admin'], requests: 2 },
    { id: 'deep', path: ['Shop', 'Admin', 'Deep'], requests: 1 },
  ])
})
