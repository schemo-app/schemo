import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createPinia, setActivePinia } from 'pinia'
import { vite } from './vite.mjs'

globalThis.window = new EventTarget()
globalThis.transferService = {}
globalThis.specService = {}
globalThis.collectionsStore = {}
globalThis.toasts = []

const load = await vite({
  '/bindings/schemo/internal/convert/index.ts': 'export const Transfer = globalThis.transferService; export const Specs = globalThis.specService',
  '/src/i18n/index.ts': 'export const t = (key) => key',
  '/src/composables/useToast.ts': 'export const useToast = () => ({ show: (...said) => { globalThis.toasts.push(said) } })',
  '/src/composables/useGettingStarted.ts': 'export function markStep() {}',
  '/src/lib/clipboard.ts': 'export async function copyToClipboard() { return true }',
  '/src/lib/calls.ts': 'export const callOrToast = async (call) => call.catch(() => undefined)',
  '/src/stores/collections.ts': 'export const useCollectionsStore = () => globalThis.collectionsStore',
  '/src/stores/workspaces.ts': 'export const useWorkspacesStore = () => ({})',
})
const { useTransferStore } = await load('/src/stores/transfer.ts')

test('the dialogs stay busy until the last of several reads has come back', async () => {
  setActivePinia(createPinia())
  const transfer = useTransferStore()
  const answers = []
  globalThis.transferService.PreviewText = () => new Promise((resolve) => answers.push(resolve))

  const first = transfer.previewText('curl', 'curl a', '', true)
  const second = transfer.previewText('curl', 'curl ab', '', true)
  assert.equal(transfer.busy, true)

  answers[0]({ token: 'first' })
  assert.deepEqual(await first, { token: 'first' })
  assert.equal(transfer.busy, true)

  answers[1]({ token: 'second' })
  await second
  assert.equal(transfer.busy, false)
})

test('updating from a description reads the tree, then the open tabs that are still in it', async () => {
  setActivePinia(createPinia())
  const transfer = useTransferStore()
  const read = []
  const request = (id) => ({ id, name: id })
  Object.assign(globalThis.collectionsStore, {
    tree: [{ id: 'shop', items: [request('kept'), request('gone')], children: [] }],
    async load() { this.tree = [{ id: 'shop', items: [request('kept')], children: [] }] },
  })
  globalThis.specService.Apply = async () => ({ added: 0, updated: 1, removed: 1 })
  const editor = (id, unsaved = false) => ({
    unsaved: { value: unsaved },
    node: { value: { id } },
    flushExamples: async () => {},
    discardNode: async () => { read.push(id) },
  })

  assert.equal(await transfer.specApply('token', {}, [editor('kept'), editor('gone')]), true)
  assert.deepEqual(read, ['kept'])
})

test('a quiet read that fails answers nothing and says nothing', async () => {
  setActivePinia(createPinia())
  const transfer = useTransferStore()
  globalThis.transferService.PreviewText = () => Promise.reject(new Error('not a command yet'))

  assert.equal(await transfer.previewText('curl', 'cur', '', true), null)
  assert.equal(transfer.busy, false)
})

test('a dropped path uses the file preview and releases busy after a failed read', async () => {
    setActivePinia(createPinia())
    const transfer = useTransferStore()
    const calls = []
    globalThis.transferService.PreviewPath = async (...args) => {
        calls.push(args)
        return { token: 'dropped', file: 'collection.json' }
    }

    assert.deepEqual(await transfer.previewPath('postman', '/tmp/collection.json'), {
        token: 'dropped', file: 'collection.json',
    })
    assert.deepEqual(calls, [['postman', '/tmp/collection.json']])

    globalThis.transferService.PreviewPath = async () => { throw new Error('unreadable file') }
    assert.equal(await transfer.previewPath('postman', '/tmp/missing.json'), null)
    assert.equal(transfer.busy, false)
})

test('an export that lost an authorization is announced as a warning', async () => {
  setActivePinia(createPinia())
  const transfer = useTransferStore()
  globalThis.toasts.length = 0

  globalThis.transferService.Export = async () => ({ file: 'shop.yaml', authLeftOut: 0 })
  assert.equal(await transfer.exportSave('id', 'openapi', false), true)
  globalThis.transferService.Export = async () => ({ file: 'shop.yaml', authLeftOut: 2 })
  assert.equal(await transfer.exportSave('id', 'openapi', false), true)
  await transfer.copy('text', 'copied', { authLeftOut: 1, requestsLeftOut: 2 })

  assert.deepEqual(globalThis.toasts, [
    ['transfer.saved'],
    ['transfer.saved · transfer.authLeftOut', 'error'],
    ['copied · transfer.requestsLeftOut · transfer.authLeftOut', 'error'],
  ])
})

test('a cancelled save dialog says nothing', async () => {
  setActivePinia(createPinia())
  const transfer = useTransferStore()
  globalThis.toasts.length = 0
  globalThis.transferService.Export = async () => ({ authLeftOut: 2 })

  assert.equal(await transfer.exportSave('id', 'openapi', false), false)
  assert.deepEqual(globalThis.toasts, [])
})
