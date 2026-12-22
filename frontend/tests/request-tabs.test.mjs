import assert from 'node:assert/strict'
import { afterEach, beforeEach, test } from 'node:test'
import { resolve } from 'node:path'
import { createPinia, disposePinia, setActivePinia } from 'pinia'
import { vite } from './vite.mjs'

// Request tabs from the strip down to their drafts, over Go's half kept in memory.
globalThis.window = new EventTarget()
globalThis.document = Object.assign(new EventTarget(), { createElement: () => ({}) })
const ports = globalThis.requestTabs = {
  Drafts: {}, History: {}, Scripts: {}, Collections: {}, Workspaces: {}, Environments: {}, listeners: new Map(),
}
const listeners = ports.listeners

const runtimePath = resolve('node_modules/@wailsio/runtime/dist').replaceAll('\\', '/')
const runtime = `export { CancellablePromise, CancelError } from '${runtimePath}/cancellable.js';
export * as Create from '${runtimePath}/create.js';
export const Events = { On: (name, handler) => {
  const held = globalThis.requestTabs.listeners.get(name) ?? new Set();
  globalThis.requestTabs.listeners.set(name, held.add(handler));
  return () => held.delete(handler);
} };`
const load = await vite({
  '@wailsio/runtime': runtime,
  '/@wailsio/runtime/dist/index.js': runtime,
  '/bindings/schemo/internal/agent/index.ts': 'export const Extension = {}',
  '/bindings/schemo/internal/cloud/index.ts': 'export const Publications = { List: async () => [] }',
  '/bindings/schemo/internal/request/index.ts': `const ports = globalThis.requestTabs;
    export const Drafts = ports.Drafts; export const History = ports.History;
    export const Cookies = {}; export const Runs = {};`,
  '/bindings/schemo/internal/script/index.ts': 'export const Scripts = globalThis.requestTabs.Scripts',
  '/bindings/schemo/internal/workspace/index.ts': `const ports = globalThis.requestTabs;
    export const Collections = ports.Collections; export const Workspaces = ports.Workspaces;
    export const Environments = ports.Environments;`,
  '/src/composables/useSettings.ts': 'export const useSettings = () => ({ settings: { value: null } })',
  '/src/lib/intents.ts': 'export const focusUrlField = () => {}',
  '/src/composables/usePlatform.ts': 'export const usePlatform = () => ({ isMac: { value: false }, customTitlebar: { value: true } })',
  '/src/composables/useLocale.ts': 'export const useLocale = () => ({ locale: { value: "en" } })',
  '/src/composables/useGettingStarted.ts': 'export function markStep() {}',
})
const { CancellablePromise } = await load('@wailsio/runtime')
const { useTabsStore } = await load('/src/stores/tabs.ts')
const { useCollectionsStore } = await load('/src/stores/collections.ts')
const { useEnvironmentsStore } = await load('/src/stores/environments.ts')
const { useWorkspacesStore } = await load('/src/stores/workspaces.ts')
const { useToast } = await load('/src/composables/useToast.ts')
const { enterWorkspace } = await load('/src/lib/switchWorkspace.ts')
const content = await load('/src/stores/content.ts')

const answer = (value) => CancellablePromise.resolve(value)
// Go takes what the window sends as JSON.
const copyOf = (value) => JSON.parse(JSON.stringify(value))
const refuse = (code) => CancellablePromise.reject(Object.assign(new Error(code), { cause: { code } }))
const wait = (ms = 15) => new Promise((done) => setTimeout(done, ms))
const toast = useToast()

let drafts, nodes, scripts, strip, cancelled, pinia

const blank = (id, fields = {}) => ({
  id, method: 'GET', url: '', body: '', bodyKind: 'raw', params: [], headers: [], pathParams: [], form: [],
  auth: { type: '', fields: {} }, settled: true, ...fields,
})
const originOf = (node) => JSON.stringify([node.method, node.url, node.body])
const savedOf = (node) => blank(node.id, { method: node.method, url: node.url, body: node.body, settled: false, origin: originOf(node) })
const treeOf = () => [{ id: 'shop', name: 'Shop', children: [], items: [...nodes.values()].map((node) => ({ ...node })) }]

beforeEach(() => {
  drafts = new Map(); nodes = new Map(); scripts = new Map(); cancelled = []
  strip = { workspace: 'A', tabs: [{ id: 't1', kind: 'request', draftId: 'tab:1' }], active: 't1' }
  let made = 0
  Object.assign(ports.Drafts, {
    Open(id) {
      const kept = drafts.get(id)
      if (id.startsWith('tab:')) return answer({ workspace: 'A', draft: copyOf(kept ?? blank(id)) })
      const node = nodes.get(id)
      if (!node) return refuse('notFound')
      const saved = savedOf(node)
      return answer({ workspace: 'A', node: { ...node }, saved, draft: copyOf(kept ?? saved) })
    },
    Save: (_, draft) => { drafts.set(draft.id, copyOf(draft)); return answer() },
    Discard: (_, id) => { drafts.delete(id); return answer() },
    Preview: () => answer({ missing: [], projected: [], auto: [] }),
    Copy: (from, to) => { drafts.set(to, { ...copyOf(drafts.get(from) ?? blank(to)), id: to }); return answer() },
    Send: () => answer('send-1'),
    SaveAsNode(collectionId, name, draft) {
      const node = { id: `node-${++made}`, name, method: draft.method, url: draft.url, body: draft.body, collectionId }
      nodes.set(node.id, node)
      return answer({ ...node })
    },
    SaveNode(draft) {
      const node = nodes.get(draft.id)
      if (draft.origin && draft.origin !== originOf(node)) return refuse('staleRevision')
      nodes.set(draft.id, { ...node, method: draft.method, url: draft.url, body: draft.body })
      drafts.delete(draft.id)
      return ports.Drafts.Open(draft.id)
    },
  })
  Object.assign(ports.History, { Cancel: (id) => { cancelled.push(id); return answer(true) } })
  Object.assign(ports.Scripts, {
    Scripts: (id) => answer(scripts.get(id) ?? null),
    // Scripts are kept beside a draft or a request that exists.
    SaveScripts: (id, value) => { if (!drafts.has(id) && !nodes.has(id)) return refuse('notFound'); scripts.set(id, value); return answer(value) },
    Chain: () => answer([]),
  })
  ports.Collections.Tree = () => answer(treeOf())
  ports.Workspaces.Tabs = () => answer(copyOf(strip))
  ports.Workspaces.SaveTabs = (saved) => { strip = copyOf(saved); return answer() }
  pinia = createPinia()
  setActivePinia(pinia)
  toast.clear()
})

afterEach(() => {
  content.keepOnly([])
  disposePinia(pinia)
  setActivePinia(undefined)
})

// What is on the disk is all a restart keeps.
async function restart() {
  await content.flushAll()
  content.keepOnly([])
  disposePinia(pinia)
  pinia = createPinia()
  setActivePinia(pinia)
  return open()
}

async function open() {
  useWorkspacesStore().state = { activeId: 'A', workspaces: [{ id: 'A' }] }
  useCollectionsStore()
  const tabs = useTabsStore()
  await tabs.load()
  await wait()
  return tabs
}

async function openSaved(fields = {}) {
  nodes.set('n1', { id: 'n1', name: 'Items', method: 'GET', url: 'https://a.test/v1', body: '', collectionId: 'shop', ...fields })
  strip = { workspace: 'A', tabs: [{ id: 't1', kind: 'request', ref: 'n1', draftId: 'n1' }], active: 't1' }
  return open()
}

// Changed by a sync, an agent or another window.
async function changeElsewhere(change) {
  change()
  for (const heard of listeners.get('changed') ?? []) heard({ data: { kind: 'request', workspace: 'A' } })
  await wait(60)
}

async function isAsked(tabs, id) {
  const closing = tabs.close(id)
  await wait()
  const asked = content.leavePending.value !== null
  if (asked) await content.answerUnsaved('cancel')
  await closing
  return asked
}

test('a new request that was edited and never sent asks after a restart, and so does its copy', async () => {
  let tabs = await open()
  tabs.pane.setUrl('https://a.test/unsent')
  tabs = await restart()
  assert.equal(tabs.pane.url, 'https://a.test/unsent')
  await tabs.duplicate('t1')
  await wait()
  assert.equal(await isAsked(tabs, tabs.activeId), true)
  assert.equal(await isAsked(tabs, 't1'), true)
})

test('a new request that was sent closes without a question after a restart', async () => {
  let tabs = await open()
  tabs.pane.setUrl('https://a.test/sent')
  await tabs.pane.send()
  await content.requestOf('t1').draft.finishSend({ id: 'send-1', url: 'https://a.test/sent', method: 'GET' })
  tabs = await restart()
  assert.equal(tabs.pane.url, 'https://a.test/sent')
  assert.equal(await isAsked(tabs, 't1'), false)
})

test('a send that never went out, and edits made while one ran, leave the request unsaved', async () => {
  const tabs = await open()
  const { draft } = content.requestOf('t1')
  tabs.pane.setUrl('https://{{host}}/')
  await tabs.pane.send()
  draft.refuseSend('send-1', { code: 'unknownVariable' })
  assert.equal(await isAsked(tabs, 't1'), true)

  tabs.pane.setUrl('https://a.test/')
  await tabs.pane.send()
  tabs.pane.setBody('typed meanwhile')
  await draft.finishSend({ id: 'send-1', url: 'https://a.test/', method: 'GET' })
  assert.equal(await isAsked(tabs, 't1'), true)
  tabs.pane.setBody('')
  assert.equal(await isAsked(tabs, 't1'), false)
})

test('a preview from the history that was kept and edited asks before it closes', async () => {
  const tabs = await open()
  ports.Drafts.FromRecord = (id) => { drafts.set(id, blank(id, { url: 'https://a.test/past' })); return answer() }
  ports.History.Read = () => new CancellablePromise(() => {})
  void tabs.openRecord('record')
  await wait()
  const id = tabs.activeId
  tabs.keep(id)
  await wait()
  tabs.pane.setBody('work')
  assert.equal(await isAsked(tabs, id), true)
})

test('saving a request to a collection keeps its answer and its running connection', async () => {
  const tabs = await open()
  tabs.pane.setMethod('GET', 'ws')
  tabs.pane.setUrl('wss://a.test')
  await tabs.pane.send()
  const instance = content.requestOf('t1')
  await instance.showRecord({ id: 'send-1', url: 'wss://a.test', active: true, method: 'GET' })

  assert.equal(await useCollectionsStore().saveDraft('shop', 'Socket', 'tab:1'), true)
  await wait()
  assert.equal(content.requestOf('t1'), instance)
  assert.equal(instance.response.value.id, 'send-1')
  assert.equal(content.ownerOf('send-1'), instance)
  assert.equal(tabs.pane.loading, true)
  assert.deepEqual(cancelled, [])
  assert.equal(tabs.pane.bound, true)
  assert.equal(tabs.pane.dirty, false)
})

test('what is typed while a new request is being saved is an unsaved edit of the saved one', async () => {
  const tabs = await open()
  tabs.pane.setUrl('https://a.test/one')
  const saveAsNode = ports.Drafts.SaveAsNode
  ports.Drafts.SaveAsNode = (...args) => { tabs.pane.setBody('later'); return saveAsNode(...args) }
  await useCollectionsStore().saveDraft('shop', 'One', 'tab:1')
  assert.equal(tabs.pane.dirty, true)
  assert.equal(await tabs.pane.saveNode(), true)
  assert.equal(nodes.get('node-1').body, 'later')
  await wait()
  assert.equal(drafts.has('tab:1'), false)
})

test('an open request without edits follows a change made elsewhere', async () => {
  const tabs = await openSaved()
  await changeElsewhere(() => nodes.set('n1', { ...nodes.get('n1'), url: 'https://a.test/v2' }))
  assert.equal(tabs.pane.url, 'https://a.test/v2')
  assert.equal(tabs.pane.dirty, false)
  assert.equal(tabs.pane.outdated, false)
})

test('edits over a request changed elsewhere are marked and replace it only when told to', async () => {
  const tabs = await openSaved()
  tabs.pane.setBody('mine')
  await changeElsewhere(() => nodes.set('n1', { ...nodes.get('n1'), url: 'https://a.test/v2' }))
  assert.equal(tabs.pane.body, 'mine')
  assert.equal(tabs.pane.outdated, true)

  const refused = tabs.pane.saveNode()
  await wait()
  assert.equal(content.newerPending.value.name, 'Items')
  content.answerNewer('cancel')
  assert.equal(await refused, false)
  assert.equal(nodes.get('n1').url, 'https://a.test/v2')

  const replacing = tabs.pane.saveNode()
  await wait()
  content.answerNewer('replace')
  assert.equal(await replacing, true)
  assert.deepEqual([nodes.get('n1').url, nodes.get('n1').body], ['https://a.test/v1', 'mine'])
  assert.equal(tabs.pane.outdated, false)
})

test('the newer version can be loaded in place of the edits, and survives a restart as the newer one', async () => {
  let tabs = await openSaved()
  tabs.pane.setBody('mine')
  await content.flushAll()
  nodes.set('n1', { ...nodes.get('n1'), url: 'https://a.test/v2' })
  tabs = await restart()
  assert.equal(tabs.pane.outdated, true)
  const saving = tabs.pane.saveNode()
  await wait()
  content.answerNewer('reload')
  assert.equal(await saving, false)
  assert.deepEqual([tabs.pane.url, tabs.pane.body, tabs.pane.dirty], ['https://a.test/v2', '', false])
})

test('a save that meets a change nobody was told of yet asks as well', async () => {
  const tabs = await openSaved()
  tabs.pane.setBody('mine')
  nodes.set('n1', { ...nodes.get('n1'), url: 'https://a.test/v2' })
  const saving = tabs.pane.saveNode()
  await wait()
  assert.notEqual(content.newerPending.value, null)
  content.answerNewer('cancel')
  await saving
  assert.equal(nodes.get('n1').url, 'https://a.test/v2')
})

test('the news of a tab\'s own save changes nothing in it', async () => {
  const tabs = await openSaved()
  tabs.pane.setBody('mine')
  await tabs.pane.saveNode()
  tabs.pane.setBody('mine, then more')
  await changeElsewhere(() => {})
  assert.equal(tabs.pane.body, 'mine, then more')
  assert.equal(tabs.pane.outdated, false)
})

test('unsaved edits of a request deleted elsewhere stay as a new request, and an unedited tab closes', async () => {
  const tabs = await openSaved()
  scripts.set('n1', { pre: 'check()', post: '' })
  await tabs.pane.loadScripts()
  tabs.pane.setBody('mine')
  await changeElsewhere(() => nodes.delete('n1'))
  assert.equal(tabs.tabs.length, 1)
  assert.equal(tabs.activeTab.ref, undefined)
  assert.deepEqual([tabs.pane.body, tabs.pane.bound, tabs.pane.dirty], ['mine', false, true])
  assert.equal(scripts.get(tabs.activeTab.draftId).pre, 'check()')
  assert.match(toast.message.value, /Items/)

  await openSaved()
  await changeElsewhere(() => nodes.delete('n1'))
  assert.equal(tabs.tabs.some((tab) => tab.ref === 'n1'), false)
})

test('a request removed in this window closes with its edits', async () => {
  const tabs = await openSaved()
  await useCollectionsStore().load()
  tabs.pane.setBody('mine')
  ports.Collections.Delete = (id) => { nodes.delete(id); return answer() }
  await useCollectionsStore().remove('n1')
  assert.deepEqual(tabs.tabs, [])
})

test('closed tabs come back in their places with their drafts, the last one first', async () => {
  strip.tabs.push({ id: 't2', kind: 'request', draftId: 'tab:2' }, { id: 't3', kind: 'history' })
  const tabs = await open()
  tabs.pane.setUrl('https://a.test/kept')
  const closing = tabs.close('t1')
  await wait()
  await content.answerUnsaved('discard')
  await closing
  await tabs.close('t3')
  await wait()
  assert.deepEqual(tabs.tabs.map((tab) => tab.id), ['t2'])

  tabs.reopenClosed()
  assert.deepEqual(tabs.tabs.map((tab) => tab.id), ['t2', 't3'])
  tabs.reopenClosed()
  await wait()
  assert.deepEqual(tabs.tabs.map((tab) => tab.id), ['t1', 't2', 't3'])
  assert.equal(tabs.pane.url, 'https://a.test/kept')
  assert.equal(tabs.pane.dirty, true)
  assert.equal(tabs.canReopen, false)
})

test('tabs closed together find their places again, and an empty one is not remembered', async () => {
  strip.tabs = ['a', 'b', 'c', 'd'].map((id) => ({ id, kind: 'request', draftId: `tab:${id}` }))
  strip.active = 'b'
  for (const id of ['a', 'c']) drafts.set(`tab:${id}`, blank(`tab:${id}`, { url: `https://a.test/${id}` }))
  const tabs = await open()
  await tabs.closeOthers('b')
  await wait()
  assert.equal(drafts.has('tab:d'), false)
  tabs.reopenClosed()
  tabs.reopenClosed()
  assert.deepEqual(tabs.tabs.map((tab) => tab.id), ['a', 'b', 'c'])
  assert.equal(tabs.canReopen, false)
})

test('a closed tab whose request is gone is passed over', async () => {
  const tabs = await openSaved()
  await useCollectionsStore().load()
  await tabs.close('t1')
  await changeElsewhere(() => nodes.delete('n1'))
  tabs.reopenClosed()
  assert.deepEqual(tabs.tabs, [])
  assert.equal(tabs.canReopen, false)
})

test('a send refused before it was claimed still tells its tab why', async () => {
  const tabs = await open()
  const { holdAnswer } = await load('/src/lib/earlyAnswers.ts')
  tabs.pane.setUrl('https://{{host}}/')
  holdAnswer('send-1', { failed: { code: 'unknownVariable', args: { variable: 'host', count: '1' } } })
  await tabs.pane.send()
  assert.equal(tabs.pane.loading, false)
  assert.equal(tabs.pane.takeRefusal().code, 'unknownVariable')
  assert.equal(tabs.pane.refusal, null)
})

test('a command pasted over a request can be undone whole, and into an empty one it cannot', async () => {
  const tabs = await open()
  ports.Drafts.Paste = () => answer({ reading: { kind: 'ok' }, draft: blank('', { method: 'POST', url: 'https://b.test', body: 'theirs' }) })
  assert.equal((await tabs.pane.pasteCommand('curl')).undo, undefined)

  tabs.pane.setMethod('PUT')
  tabs.pane.setUrl('https://a.test/{id}?x=1')
  tabs.pane.setBody('mine')
  const { undo } = await tabs.pane.pasteCommand('curl')
  assert.equal(tabs.pane.body, 'theirs')
  undo()
  assert.deepEqual([tabs.pane.method, tabs.pane.url, tabs.pane.body], ['PUT', 'https://a.test/{id}?x=1', 'mine'])
  assert.equal(tabs.pane.params[0].name, 'x')
  assert.equal(tabs.pane.dirty, true)
})

test('an undo offered in one workspace is withdrawn on entering another, and one that fails says so', async () => {
  await open()
  const environments = useEnvironmentsStore()
  const variable = { id: 'v', name: 'HOST', kind: 'text', value: 'a.test', enabled: true }
  Object.assign(ports.Environments, {
    State: () => answer({ environments: [], globals: [variable], activeId: '' }),
    RemoveVariable: () => answer(),
    AddVariable: () => refuse('environmentReadOnly'),
    EnsureDefaults: () => answer(),
  })
  await environments.load()
  await environments.removeVar(null, 'v')
  toast.runAction()
  await wait()
  assert.equal(toast.kind.value, 'error')
  assert.match(toast.message.value, /Could not put it back/)

  await environments.removeVar(null, 'v')
  assert.notEqual(toast.action.value, null)
  ports.History.List = () => answer([])
  await enterWorkspace().catch(() => {})
  assert.equal(toast.action.value, null)
})

test('a workspace that cannot be opened says so', async () => {
  await open()
  const { switchWorkspace } = await load('/src/lib/switchWorkspace.ts')
  ports.Workspaces.Switch = () => refuse('workspaceMissing')
  await switchWorkspace('B')
  assert.match(toast.message.value, /That workspace is gone/)
})

test('"New request" in the palette opens a tab', async () => {
  const tabs = await open()
  const { useSearchStore } = await load('/src/stores/search.ts')
  useSearchStore().run({ id: 'new-request' })
  assert.equal(tabs.tabs.length, 2)
  assert.notEqual(tabs.activeId, 't1')
})
