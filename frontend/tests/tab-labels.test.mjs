import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const { tabLabels } = await load('/src/lib/tabLabels.ts')
const texts = (titles) => tabLabels(titles).map((label) => label.text)

test('tabs of one host are told apart by path, and a lone one keeps its host', () => {
  assert.deepEqual(texts(['api.test/v1/users', 'api.test/v1/orders', 'other.test/health']),
    ['/v1/users', '/v1/orders', 'other.test/health'])
  assert.deepEqual(texts(['{{host}}/a', '{{host}}/b', '{{host}}']), ['/a', '/b', '{{host}}'])
})

test('a query is shown only where the paths are the same', () => {
  assert.deepEqual(texts(['api.test/items?page=1', 'api.test/items?page=2', 'api.test/users?x=1']),
    ['/items?page=1', '/items?page=2', '/users'])
})

test('a saved name stays as it was given, unless it is the address it was saved under', () => {
  const labels = tabLabels(['List / all users', 'v1/users', 'localhost:8080/users', 'localhost:8080/orders'])
  assert.deepEqual(labels.map((label) => [label.text, label.address, label.host]), [
    ['List / all users', false, ''], ['v1/users', false, ''],
    ['/users', true, 'localhost:8080'], ['/orders', true, 'localhost:8080'],
  ])
})
