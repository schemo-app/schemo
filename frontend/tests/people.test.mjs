import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const { avatarColor, parseEmails } = await load('/src/lib/people.ts')

test('a pasted list is split on spaces, commas and semicolons, unwrapped and lowered', () => {
  assert.deepEqual(parseEmails('Ann@Studio.dev, <bob@studio.dev>; carol@studio.dev\nann@studio.dev'), {
    ok: ['ann@studio.dev', 'bob@studio.dev', 'carol@studio.dev'],
    bad: [],
  })
})

test('what does not read as an address is handed back as typed', () => {
  assert.deepEqual(parseEmails('ann@studio.dev bob@studio, @x.io'), { ok: ['ann@studio.dev'], bad: ['bob@studio', '@x.io'] })
})

test('the same address always gets the same avatar colour', () => {
  assert.equal(avatarColor('ann@studio.dev'), avatarColor('ann@studio.dev'))
  assert.match(avatarColor(''), /^#[0-9a-f]{6}$/)
})
