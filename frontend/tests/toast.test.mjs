import assert from 'node:assert/strict'
import { test } from 'node:test'
import { vite } from './vite.mjs'

const load = await vite()
const { useToast } = await load('/src/composables/useToast.ts')

test('a confirmation leaves on its own, and the next one starts its own countdown', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const toast = useToast()
  toast.show('Saved')
  t.mock.timers.tick(2000)
  toast.show('Copied')
  t.mock.timers.tick(2000)
  assert.equal(toast.message.value, 'Copied')
  t.mock.timers.tick(400)
  assert.equal(toast.message.value, '')
})

test('a failure of a request goes away with its tab, and any other stays', () => {
  const toast = useToast()
  toast.showInTab('No answer')
  toast.leaveTab()
  assert.equal(toast.message.value, '')
  toast.showInTab('No answer')
  toast.show('Not saved', 'error')
  toast.leaveTab()
  assert.equal(toast.message.value, 'Not saved')
  toast.clear()
})

test('a failure and an offer stay until they are closed', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const toast = useToast()
  let undone = 0
  toast.show('Saved')
  toast.show('Could not save', 'error')
  t.mock.timers.tick(60_000)
  assert.equal(toast.message.value, 'Could not save')
  toast.clear()
  assert.equal(toast.message.value, '')

  toast.show('Deleted', 'info', { label: 'Undo', run: () => undone++ })
  t.mock.timers.tick(60_000)
  assert.equal(toast.sticky.value, true)
  toast.runAction()
  assert.equal(undone, 1)
  assert.equal(toast.message.value, '')
})
