import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const schema = await load('/src/lib/schema.ts')

const words = {
  values: 'Values', byDefault: 'Default', atLeast: 'at least {n}', atMost: 'at most {n}',
  range: '{min}–{max}', length: 'Length', items: 'Items',
}

test('a type is written with its elements and its format', () => {
  assert.equal(schema.typeLabel({ type: 'array', items: 'integer' }), 'integer[]')
  assert.equal(schema.typeLabel({ type: 'string', format: 'date-time' }), 'string (date-time)')
  assert.equal(schema.typeLabel({ type: 'array' }), 'array')
  assert.equal(schema.typeLabel(null), '')
})

test('the allowed values and every bound are said, each once', () => {
  assert.deepEqual(schema.constraints({
    type: 'integer', enum: ['10', '50'], default: '10', minimum: 1, maximum: 100,
  }, words), ['Values: 10, 50', 'Default: 10', '1–100'])
  assert.deepEqual(schema.constraints({ type: 'string', maxLength: 64 }, words), ['Length: at most 64'])
  assert.deepEqual(schema.constraints({ type: 'array', minItems: 1 }, words), ['Items: at least 1'])
  assert.deepEqual(schema.constraints({ type: 'integer', minimum: 0 }, words), ['at least 0'])
})

test('an answer lists only the fields that say more than its example, under the paths that hold them', () => {
  const field = (name, schema = {}, description = '') => ({ name, description, schema: { type: 'string', ...schema } })
  const fields = [
    field('data', { type: 'array', items: 'object' }),
    field('data[].id'),
    field('data[].attributes', { type: 'object' }),
    field('data[].attributes.status', { enum: ['active', 'archived'] }),
    field('links', { type: 'object' }),
    field('links.self'),
    field('links.next', { nullable: true }),
    field('meta.total', { type: 'integer' }, 'All matching rows'),
  ]
  assert.deepEqual(schema.telling(fields).map((one) => one.name),
    ['data', 'data[].attributes', 'data[].attributes.status', 'links', 'links.next', 'meta.total'])
  assert.deepEqual(schema.telling([field('id'), field('name')]), [])
})
