import assert from 'node:assert/strict'
import { beforeEach, test } from 'node:test'
import { resolve } from 'node:path'
import { effectScope, h, nextTick, reactive, ref } from 'vue'
import { draw, keyEvent } from './dom.mjs'
import { clientComponent, vite } from './vite.mjs'

// The keys of the request line, of the save panel, of the tree and of the tab strip.
globalThis.window = new EventTarget()
let layer = null
globalThis.document = Object.assign(new EventTarget(), {
  querySelector: () => layer, getElementById: () => null, documentElement: { style: {} },
})
const ports = globalThis.requestKeys = { tabs: {}, collections: {}, written: [] }

const runtimePath = resolve('node_modules/@wailsio/runtime/dist').replaceAll('\\', '/')
const runtime = `export { CancellablePromise, CancelError } from '${runtimePath}/cancellable.js';
  export * as Create from '${runtimePath}/create.js'; export const Events = { On: () => () => {} };
  export const Browser = {}; export const Clipboard = {}; export const Window = {}; export const Application = {};`
const named = `import { h } from 'vue';
  const slot = (tag) => ({ inheritAttrs: false, setup: (_, { attrs, slots }) => () => h(tag, attrs, slots.default?.()) });`
const real = ['RequestBuilder', 'SaveRequestPopover', 'MissingVarsPopover', 'AppTabStrip', 'ShortcutsPane', 'UnsavedDialog']
const load = await vite({
  '@wailsio/runtime': runtime,
  '/@wailsio/runtime/dist/index.js': runtime,
  'reka-ui': `${named}
    export const PopoverRoot = { props: ['open'], setup: (props, { slots }) => () => h('popover', { open: props.open }, slots.default?.()) };
    ${['PopoverAnchor', 'PopoverTrigger', 'DropdownMenuRoot', 'DropdownMenuTrigger', 'ContextMenuRoot', 'ContextMenuTrigger']
      .map((name) => `export const ${name} = slot('${name}');`).join('\n')}`,
  '/src/i18n/index.ts': `export const t = (key, args) => args?.name ? key + ' ' + args.name : key;
    export const describeFailure = String; export const formatNumber = String;`,
  '/src/stores/tabs.ts': 'export const useTabsStore = () => globalThis.requestKeys.tabs',
  '/src/stores/collections.ts': 'export const useCollectionsStore = () => globalThis.requestKeys.collections',
  '/src/stores/environments.ts': 'export const useEnvironmentsStore = () => ({ activeEnvironment: null })',
  '/src/composables/useTabView.ts': `export const useTabView = () => (tab) => ({
    request: { node: { value: { name: tab.id } }, draft: { changed: { value: false }, outdated: { value: false } } },
    draft: null, view: { title: tab.id, address: '', method: 'GET', icon: null } })`,
  '/src/composables/usePlatform.ts': 'export const usePlatform = () => ({ isMac: { value: false }, customTitlebar: { value: true } })',
  '/src/composables/useSettings.ts': `import { ref } from 'vue'; export const useSetting = () => ref({ size: 'medium' });
    export const useSettings = () => ({
    settings: globalThis.requestKeys.settings, write: async (patch) => globalThis.requestKeys.written.push(patch) })`,
  '/src/composables/useGettingStarted.ts': 'export function markStep() {}',
  '/src/stores/search.ts': 'export const useSearchStore = () => ({})',
  '/src/stores/transfer.ts': 'export const useTransferStore = () => ({})',
  '/src/composables/useTheme.ts': 'export const useTheme = () => ({ theme: { value: "dark" }, setTheme() {} })',
  '/src/composables/useZoom.ts': 'export const zoomIn = () => {}, zoomOut = zoomIn, zoomReset = zoomIn',
  '/src/composables/useSidebarToggle.ts': 'export const useSidebarToggle = () => ({ hidden: { value: false }, toggle() {} })',
  '/src/composables/useWholeWidth.ts': 'export const useWholeWidth = () => {}',
  '/src/composables/useVarContext.ts': 'export const provideVarContext = () => {}',
  '/src/lib/varPeek.ts': 'export const vVarPeek = {}',
}, {
  other(path) {
    if (!path.endsWith('.vue')) return undefined
    const name = path.split('/').at(-1).slice(0, -4)
    if (real.includes(name)) return clientComponent(path)
    if (name === 'SearchField') {
      return `${named} export default { inheritAttrs: false, setup(_, { attrs, expose }) {
        expose({ focus() {} }); return () => h('search', attrs) } }`
    }
    return `${named} export default slot('${name}')`
  },
})
const component = async (path) => (await load(`/src/components/${path}.vue`)).default
const RequestBuilder = await component('request/RequestBuilder')
const SaveRequestPopover = await component('collections/SaveRequestPopover')
const MissingVarsPopover = await component('request/MissingVarsPopover')
const AppTabStrip = await component('layout/AppTabStrip')
const ShortcutsPane = await component('settings/ShortcutsPane')
const { useAppMenu } = await load('/src/composables/useAppMenu.ts')
const { sendRequest } = await load('/src/lib/intents.ts')
const { useCollectionKeys } = await load('/src/composables/useTreeNavigation.ts')

const tick = () => new Promise((done) => setTimeout(done, 5))

beforeEach(() => {
  layer = null
  ports.settings = ref({ shortcuts: {} })
  ports.written = []
  ports.collections = reactive({ tree: [], collectionId: null, expanded: {} })
  ports.tabs = reactive({ tabs: [], activeId: '' })
})

function sourceOf(fields = {}) {
  const calls = []
  return reactive({
    calls, url: 'https://a.test', method: 'GET', protocol: '', options: null, loading: false, startedAt: 0, stopping: false, pendingSendId: null,
    params: [], pathParams: [], headers: [], form: [], body: '', auth: { type: '', fields: {} }, missing: [], bound: true, dirty: false, refusal: null, record: null, draftId: 'tab:1',
    async send() { calls.push('send'); this.loading = true; this.pendingSendId = 'one' },
    async cancel() { calls.push('cancel') },
    takeRefusal() { this.refusal = null },
    refreshPreview: async () => {},
    flush() {}, setUrl() {}, failSend() {},
    ...fields,
  })
}

test('Enter and the shortcut never cancel a running request; the button and Escape do', async (context) => {
  const source = sourceOf()
  const view = draw(context, { render: () => h(RequestBuilder, { source }) })
  const field = view.withClass('url-input')[0]
  const enter = () => field.props.onKeydown(keyEvent('Enter'))
  enter()
  await tick()
  enter()
  window.dispatchEvent(keyEvent('Enter', { ctrlKey: true, altKey: false, shiftKey: false, metaKey: false }))
  await tick()
  assert.deepEqual(source.calls, ['send'])

  view.withClass('send-btn')[0].props.onClick()
  assert.deepEqual(source.calls, ['send', 'cancel'])

  window.dispatchEvent(keyEvent('Escape'))
  await tick()
  assert.deepEqual(source.calls, ['send', 'cancel', 'cancel'])
})

test('the keys of the request do nothing under a dialog', async (context) => {
  const source = sourceOf()
  draw(context, { render: () => h(RequestBuilder, { source }) })
  layer = {}
  window.dispatchEvent(keyEvent('Enter', { ctrlKey: true, altKey: false, shiftKey: false, metaKey: false }))
  await tick()
  assert.deepEqual(source.calls, [])
})

test('a send asked for from the tree waits for the editor of that request', async (context) => {
  const [before, asked] = [sourceOf(), sourceOf({ draftId: 'saved' })]
  const shown = ref(before)
  draw(context, { render: () => h(RequestBuilder, { source: shown.value, key: shown.value.draftId }) })
  sendRequest('saved')
  shown.value = asked
  await tick()
  assert.deepEqual([before.calls, asked.calls], [[], ['send']])
})

test('a tab turned back to goes on counting from when its request was sent', (context) => {
  const source = sourceOf({ loading: true, pendingSendId: 'one', startedAt: Date.now() - 4200 })
  const view = draw(context, { render: () => h(RequestBuilder, { source }) })
  assert.match(view.textOf(view.withClass('send-hint')[0]), /4.?[23]\d\d/)
})

test('Escape leaves a request running while there is something else for it to close', async (context) => {
  const source = sourceOf({ loading: true, pendingSendId: 'one' })
  draw(context, { render: () => h(RequestBuilder, { source }) })
  layer = {}
  window.dispatchEvent(keyEvent('Escape'))
  layer = null
  window.dispatchEvent(keyEvent('Escape', { target: { tagName: 'INPUT' } }))
  const claim = (event) => event.preventDefault()
  window.addEventListener('keydown', claim)
  window.dispatchEvent(keyEvent('Escape'))
  window.removeEventListener('keydown', claim)
  await tick()
  assert.deepEqual(source.calls, [])

  source.protocol = 'ws'
  window.dispatchEvent(keyEvent('Escape'))
  await tick()
  assert.deepEqual(source.calls, [])
})

test('a send stopped by an unknown variable opens the list to fill it in', async (context) => {
  const source = sourceOf({ refreshPreview: async () => { source.missing = ['host'] } })
  const view = draw(context, { render: () => h(MissingVarsPopover, { source }) })
  source.refusal = { code: 'unknownVariable', args: { variable: 'host' } }
  await tick()
  assert.equal(view.all().find((one) => one.type === 'popover').props.open, true)
  assert.equal(source.refusal, null)
})

function savePanel(context, tree) {
  const saved = []
  Object.assign(ports.collections, {
    tree,
    saveDraft: async (id) => saved.push(id),
    saveDraftToNew: async (name) => saved.push(`new ${name}`),
  })
  const props = reactive({ open: false, url: 'https://a.test', defaultName: 'a.test', draftId: 'tab:1' })
  const view = draw(context, { render: () => h(SaveRequestPopover, { ...props, 'onUpdate:open': (value) => { props.open = value } }) })
  props.open = true
  return { view, saved, props, search: () => view.all().find((one) => one.type === 'search') }
}

test('with no collections the save panel offers to create one, and Save works at once', async (context) => {
  const { view, saved, search } = savePanel(context, [])
  await tick()
  assert.match(view.textOf(), /collections\.saveNoCollections/)
  assert.equal(view.withClass('save')[0].props.disabled, false)
  search().props.onKeydown(keyEvent('Enter'))
  await tick()
  assert.deepEqual(saved, ['new collections.newCollection'])
})

test('Enter in the search saves to the chosen place, and not while a word is being composed', async (context) => {
  const place = (id) => ({ id, name: id, children: [], items: [] })
  const { view, saved, search } = savePanel(context, [place('one'), place('two')])
  await tick()
  search().props.onKeydown(keyEvent('ArrowDown'))
  search().props.onKeydown(keyEvent('Enter', { isComposing: true }))
  await tick()
  assert.deepEqual(saved, [])
  search().props.onKeydown(keyEvent('Enter'))
  await tick()
  assert.deepEqual(saved, ['two'])
  assert.doesNotMatch(view.textOf(), /saveNoCollections/)
})

test('keys typed into a tab name are the name\'s own', async (context) => {
  const calls = []
  const tab = (id) => ({ id, kind: 'request', ref: id, draftId: id, pinned: false, preview: false })
  Object.assign(ports.tabs, {
    tabs: [tab('one'), tab('two')], activeId: 'one',
    activate: async (id) => calls.push(['activate', id]), close: async (id) => calls.push(['close', id]),
  })
  const view = draw(context, { render: () => h(AppTabStrip) })
  const first = view.withClass('tab')[0]
  first.props.onDblclick(Object.assign(new Event('dblclick')))
  await nextTick()
  const name = view.withClass('tab-rename')[0]
  for (const key of ['Delete', 'ArrowRight', 'Home']) {
    const event = keyEvent(key, { target: name })
    let stopped = false
    event.stopPropagation = () => { stopped = true }
    for (const listener of [name.props.onKeydown].flat()) listener(event)
    assert.equal(stopped, true)
    assert.equal(event.defaultPrevented, false)
  }
  assert.deepEqual(calls, [])
})

test('Delete that closed a tab, or pressed under a dialog, removes nothing from the tree', (context) => {
  Object.assign(ports.collections, { inCollections: true, selectedId: 'saved', pendingRemove: null })
  const scope = effectScope()
  scope.run(() => useCollectionKeys())
  context.after(() => scope.stop())

  const taken = keyEvent('Delete')
  taken.preventDefault()
  window.dispatchEvent(taken)
  layer = {}
  window.dispatchEvent(keyEvent('Delete'))
  assert.equal(ports.collections.pendingRemove, null)
  layer = null
  window.dispatchEvent(keyEvent('Delete'))
  assert.equal(ports.collections.pendingRemove, 'saved')
})

test('a shortcut goes back to its default, and asks first when another command wears that one', async (context) => {
  ports.settings.value = { shortcuts: { newTab: 'mod+J' } }
  const view = draw(context, { render: () => h(ShortcutsPane) })
  const reset = () => view.withClass('reset').flatMap((one) => one.children).find((one) => one.props.onClick)
  reset().props.onClick()
  await tick()
  assert.deepEqual(ports.written, [{ shortcuts: { newTab: null } }])

  ports.written = []
  ports.settings.value = { shortcuts: { newTab: 'mod+J', closeTab: 'mod+T' } }
  await nextTick()
  reset().props.onClick()
  await tick()
  assert.deepEqual(ports.written, [])
  view.withClass('act')[0].props.onClick()
  await tick()
  assert.deepEqual(ports.written, [{ shortcuts: { newTab: null, closeTab: 'none' } }])
})

test('recording a shortcut ends when the person goes elsewhere', async (context) => {
  const view = draw(context, { render: () => h(ShortcutsPane) })
  const recording = () => view.withClass('pressing').length
  view.withClass('combo')[0].props.onClick()
  await nextTick()
  assert.equal(recording(), 1)
  const press = new Event('pointerdown')
  Object.defineProperty(press, 'target', { value: { closest: () => null } })
  window.dispatchEvent(press)
  await nextTick()
  assert.equal(recording(), 0)
})

test('the menu saves a changed saved request and reopens a closed tab, and is off with nothing to do', (context) => {
  Object.assign(ports.tabs, { pane: { bound: true, dirty: true }, canReopen: true })
  const scope = effectScope()
  const { groups } = scope.run(() => useAppMenu())
  context.after(() => scope.stop())
  const isOff = (id) => groups.value.flatMap((group) => group.sections.flat()).find((row) => row.id === id).disabled
  assert.deepEqual([isOff('save'), isOff('reopenTab')], [false, false])
  Object.assign(ports.tabs, { pane: { bound: true, dirty: false }, canReopen: false })
  assert.deepEqual([isOff('save'), isOff('reopenTab')], [true, true])
  ports.tabs.pane = { bound: false, dirty: false }
  assert.equal(isOff('save'), false)
})
