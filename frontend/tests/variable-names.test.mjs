import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const vars = await load('/src/lib/vars.ts')

test('a variable name may hold dashes and dots, as imported ones do', () => {
  for (const name of ['base-url', 'api.v1.host', '_x', 'a1']) assert.equal(vars.isVariableName(name), true, name)
  for (const name of ['1a', '-a', '.a', 'a b', '$guid', '']) assert.equal(vars.isVariableName(name), false, name)
  assert.deepEqual(vars.parseTokens('{{ base-url }}/{{api.v1}}').map(token => token.name), ['base-url', 'api.v1'])
})

test('the names the app answers itself are read as variables', () => {
  for (const name of vars.DYNAMIC_VARIABLES) assert.deepEqual(vars.parseTokens(`{{${name}}}`).map(token => token.name), [name])
  assert.deepEqual(vars.parseTokens('{{$}} {{$1}} \\{{$guid}} {{"a": 1}}'), [])
})
