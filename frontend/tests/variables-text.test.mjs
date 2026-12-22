import assert from 'node:assert/strict'
import { test } from 'node:test'
import { effectScope } from 'vue'
import { vite } from './vite.mjs'

const load = await vite({ '/src/i18n/index.ts': 'export const t = (key, args) => args ? `${key} ${args.name}` : key' })
const { useVariablesText } = await load('/src/composables/useVariablesText.ts')
const { followRows, parseRows, rowsToText } = await load('/src/lib/bulkRows.ts')
const { SECRET_MASK } = await load('/src/lib/layout.ts')

const secret = (id, name) => ({ id, name, kind: 'secret', value: '', hasValue: true, enabled: true, position: 0 })
const plain = (id, name, value) => ({ id, name, kind: 'text', value, hasValue: false, enabled: true, position: 0 })

// A set of variables edited as text, over a Go that keeps what it is sent and hides secrets again.
function edit(context, stored) {
  const values = new Map(stored.filter((one) => one.kind === 'secret').map((one) => [one.id, `value of ${one.name}`]))
  let vars = stored
  const notices = []
  const shown = (one) => (one.kind === 'secret' ? (one.hasValue ? SECRET_MASK : '') : one.value)
  const scope = effectScope()
  const text = scope.run(() => useVariablesText({
    scope: () => 'local',
    vars: () => vars,
    shown,
    readSecret: async (id) => values.get(id),
    refuse: (reason) => notices.push(reason),
    accept: () => { notices.length = 0 },
    attempt: async (call) => { await call(); return true },
    async save(_, next) {
      for (const one of next) if (one.kind === 'secret' && !one.hasValue) values.set(one.id, one.value)
      for (const id of [...values.keys()]) if (!next.some((one) => one.id === id)) values.delete(id)
      vars = next.map((one) => (one.kind === 'secret' ? { ...one, value: '', hasValue: true } : one))
    },
  }))
  context.after(() => scope.stop())
  let rows = vars.map((one) => ({ id: one.id, name: one.name, value: shown(one), enabled: one.enabled }))
  return {
    notices,
    line: () => rowsToText(rows),
    type(next) {
      rows = followRows(parseRows(next).rows, rows)
      text.apply(rows)
    },
    async pause() { context.mock.timers.tick(500); for (let i = 0; i < 20; i++) await Promise.resolve() },
    leave: () => text.leave(),
    stored: () => vars.map((one) => [one.id, one.name, one.kind, one.kind === 'secret' ? values.get(one.id) : one.value]),
  }
}

test('a secret renamed in the text keeps its id, kind and value, also when saved half typed', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] })
  const set = edit(context, [secret('a', 'TOKEN'), plain('b', 'HOST', 'a.test')])
  for (const name of ['TOKE', 'TOK', 'TOK_', 'TOK_NEW']) {
    set.type(set.line().replace(/^\w+/, name))
    await set.pause()
  }
  assert.deepEqual(set.stored(), [['a', 'TOK_NEW', 'secret', 'value of TOKEN'], ['b', 'HOST', 'text', 'a.test']])
})

test('several secrets renamed and reordered at once stay themselves', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] })
  const set = edit(context, [secret('a', 'ONE'), secret('b', 'TWO'), secret('c', 'THREE')])
  const [one, two, three] = set.line().split('\n')
  set.type([three, one, two].join('\n'))
  set.type([three, one.replace('ONE', 'FIRST'), two].join('\n'))
  set.type([three, one.replace('ONE', 'FIRST'), two.replace('TWO', 'SECOND')].join('\n'))
  await set.pause()
  assert.deepEqual(set.stored(), [
    ['c', 'THREE', 'secret', 'value of THREE'], ['a', 'FIRST', 'secret', 'value of ONE'], ['b', 'SECOND', 'secret', 'value of TWO'],
  ])
})

test('a secret line cut, saved without and pasted back has its value again', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] })
  const set = edit(context, [secret('a', 'TOKEN'), plain('b', 'HOST', 'a.test')])
  const [token, host] = set.line().split('\n')
  set.type(host)
  await set.pause()
  assert.equal(set.stored().length, 1)
  set.type(`${host}\n${token}`)
  await set.pause()
  assert.deepEqual(set.stored()[1], ['a', 'TOKEN', 'secret', 'value of TOKEN'])
})

test('dots on a line that hides nothing, or half erased, are refused and nothing is saved', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] })
  const set = edit(context, [secret('a', 'TOKEN'), plain('b', 'HOST', 'a.test')])
  const before = set.stored()
  set.type(`${set.line()}\nOTHER: ${SECRET_MASK}`)
  await set.pause()
  assert.deepEqual(set.notices, ['environments.valueMaskedLine OTHER'])

  const partly = edit(context, [secret('a', 'TOKEN')])
  partly.type(partly.line().slice(0, -1))
  await partly.pause()
  assert.deepEqual(partly.notices, ['environments.valueMaskedLine TOKEN'])
  assert.deepEqual(partly.stored(), [['a', 'TOKEN', 'secret', 'value of TOKEN']])
  assert.deepEqual(set.stored(), before)
})

test('a new value typed over the dots is the secret from then on', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] })
  const set = edit(context, [secret('a', 'TOKEN')])
  set.type('TOKEN: fresh')
  await set.pause()
  assert.deepEqual(set.stored(), [['a', 'TOKEN', 'secret', 'fresh']])
})
