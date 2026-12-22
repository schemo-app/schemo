import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createSSRApp, reactive } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { vite } from './vite.mjs'

globalThis.publicationUi = reactive({})
globalThis.collectionUi = reactive({tree: [], collectionId: '', lastRuns: {}, loadLastRun() {}})
// Wrappers that draw their slot and nothing else, standing in for reka parts and ui components.
const box = `import {h} from 'vue'; const Box = {setup(_, {slots}) {return () => h('div', slots.default?.())}};`
const boxComponent = `<script>${box} export default Box</script>`
const empty = '<script>export default {render() {return null}}</script>'
const boxedUi = /\/ui\/(PopoverContent|TabsList|TabsTrigger|DropdownMenuContent|DropdownMenuItem|DropdownMenuSeparator|Dialog)\.vue$/
const emptyTabs = /\/collections\/(CollectionAuth|DescriptionEditor|CollectionOverview|CollectionRuns|CollectionScripts|CollectionVariables)\.vue$/

const load = await vite({
  'reka-ui': box + 'export const DialogTitle = Box, PopoverRoot = Box, PopoverTrigger = Box, TabsRoot = Box, DropdownMenuRoot = Box, DropdownMenuTrigger = Box, DropdownMenuCheckboxItem = Box, DropdownMenuRadioGroup = Box, DropdownMenuRadioItem = Box, DropdownMenuItemIndicator = Box;',
  '/src/stores/publications.ts': 'export const usePublicationsStore = () => globalThis.publicationUi; export const hostOf = () => "share.example.com"',
  '/src/stores/workspaces.ts': 'export const useWorkspacesStore = () => ({activeId: "workspace", canWrite: true})',
  '/bindings/schemo/internal/cloud/index.ts': 'export const Publications = {Details: () => Promise.resolve(globalThis.publicationDetails)}',
  '/bindings/schemo/internal/script/index.ts': 'export const Scripts = {Scripts: () => Promise.resolve(null)}',
  '/bindings/schemo/internal/workspace/index.ts': 'export const Collections = {Contents: () => Promise.resolve([])}',
  '/src/composables/useWorkspaceSnapshot.ts': `import {ref} from 'vue'; export const useWorkspaceSnapshot = initial => ({
      state: ref(Array.isArray(initial) ? initial : globalThis.publicationDetails), loading: ref(false), reset() {}, take: request => request, signal: () => new AbortController().signal,
    })`,
  '/src/stores/collections.ts': 'export const useCollectionsStore = () => globalThis.collectionUi',
  '/src/stores/transfer.ts': 'export const useTransferStore = () => ({})',
  '/src/lib/calls.ts': 'export const callOrToast = request => request',
  '/src/composables/useLevelRun.ts': `import {ref} from 'vue';
    export const useLevelRun = () => ({run: ref(null), tableRows: ref([]), resultOf() {}})`,
  '/src/stores/environments.ts': 'export const useEnvironmentsStore = () => ({})',
  '/src/stores/tabs.ts': 'export const useTabsStore = () => ({})',
  '/src/composables/usePlan.ts': 'export const usePlan = () => ({includes: () => true})',
  '/src/composables/useToast.ts': 'export const useToast = () => ({show() {}})',
  '/src/i18n/index.ts': `export const t = (key, args) => key + (args?.url ? ':' + args.url : '');
    export const te = () => true; export const currentLocale = () => 'en'; export const formatAgo = () => 'today';
    export const formatNumber = value => String(value); export const formatDate = () => 'a day';
    export const formatClock = () => '18:40'; export const daysAgo = () => 3;`,
  '/ui/Icon.vue': '<script>export default {render() {return null}}</script>',
}, {
  vue: true,
  other: (path) => boxedUi.test(path) ? boxComponent : emptyTabs.test(path) ? empty : undefined,
})
const { default: SharePopover } = await load('/src/components/cloud/SharePopover.vue')
const { default: UnpublishDialog } = await load('/src/components/cloud/UnpublishDialog.vue')
const { default: PublicationsPage } = await load('/src/components/cloud/PublicationsPage.vue')
const { default: CollectionPage } = await load('/src/components/collections/CollectionPage.vue')

function setup(page = null, changes = []) {
  const mark = {page, behind: changes.length > 0, changes}
  Object.assign(globalThis.publicationUi, {
    open: true, collection: 'collection', publication: page, asking: '', pages: [],
    preview: {collectionId: 'collection'}, markOf: () => mark,
    options: {docs: true, examples: true}, environments: [], environmentIds: [],
    report: {hidden: [], problems: []}, visibility: page?.visibility ?? 'unlisted',
    password: '', busy: false, reading: false, behind: changes.length > 0, changes,
    edit() {}, closeShare() {}, mark() {},
    selectedCollection: '', section: 'summary', period: 'month',
  })
}
const live = {url: 'https://share.example.com/page', visibility: 'unlisted', canManage: true, revision: 2, status: 'active'}
const render = () => renderToString(createSSRApp(SharePopover, {collectionId: 'collection'}))

test('a folder shows its inherited publication notice instead of a share popover', async () => {
  const page = {...live, collectionId: 'collection'}
  setup(page)
  globalThis.publicationUi.markOf = () => ({page, inheritedFrom: 'Catalog', behind: false, changes: []})
  globalThis.collectionUi.tree = [{id: 'folder', parentId: 'collection', name: 'Orders'}]
  globalThis.collectionUi.collectionId = 'folder'

  const html = await renderToString(createSSRApp(CollectionPage))
  assert.match(html, /class="publication-notice"/)
  assert.match(html, /publications.visibleOnPage/)
  assert.match(html, /publications.inheritedPublication/)
  assert.doesNotMatch(html, /class="share-btn|class="share-pop/)
})

test('a folder without an active parent publication has no publication controls', async () => {
  setup()
  globalThis.collectionUi.tree = [{id: 'folder', parentId: 'collection', name: 'Orders'}]
  globalThis.collectionUi.collectionId = 'folder'

  for (const page of [null, {...live, pendingUnpublish: true}, {...live, status: 'taken_down'}]) {
    globalThis.publicationUi.markOf = () => ({page, inheritedFrom: page ? 'Catalog' : ''})
    const html = await renderToString(createSSRApp(CollectionPage))
    assert.doesNotMatch(html, /publication-notice|class="share-btn|class="share-pop/)
  }
})

test('the root collection retains its share popover', async () => {
  setup()
  globalThis.collectionUi.tree = [{id: 'collection', name: 'Catalog'}]
  globalThis.collectionUi.collectionId = 'collection'

  const html = await renderToString(createSSRApp(CollectionPage))
  assert.match(html, /class="share-btn/)
  assert.doesNotMatch(html, /publication-notice/)
})

test('the draft has one access and environment form and the initial publish action', async () => {
  setup()
  const html = await render()
  assert.equal((html.match(/class="publication-field"/g) ?? []).length, 2)
  assert.match(html, /publications.headline/)
  assert.match(html, /publications.hiddenNothing/)
  assert.doesNotMatch(html, /publications.showOnPage/)
})

// The page as each of its tabs draws it.
async function renderPage(section) {
  globalThis.publicationUi.section = section
  return renderToString(createSSRApp(PublicationsPage))
}

test('the publications page reads one page at a time through its tabs', async () => {
  const page = {...live, collectionId: 'collection', status: 'active'}
  setup(page, [{sign: '+', method: 'GET', name: 'New request'}])
  globalThis.publicationUi.pages = [page]
  globalThis.collectionUi.tree = [{id: 'collection', name: 'Catalog'}]
  globalThis.publicationDetails = {views: 17, imports: 3, versions: [
    {revision: 2, publishedAt: 2, requests: 4, environmentName: 'Production', restoredFrom: 0},
    {revision: 1, publishedAt: 1, requests: 3, environmentName: 'Stage', restoredFrom: 0},
  ], activity: {series: [1, 2, 3], views: 6, imports: 1, opens: 4, tries: 2, readers: 3, previousViews: 3,
    top: [{requestId: 'node', method: 'GET', name: 'List products', opens: 4}]}}

  const summary = await renderPage('summary')
  for (const key of ['sectionSummary', 'changes', 'versions', 'sectionAccess', 'sectionLook', 'viewsTitle',
    'mostOpened', 'changesWait', 'afterUpdate', 'newDetail', 'events', 'firstPublication', 'publishedVersion', 'factTries',
    'factReaders', 'visUnlisted']) {
    assert.match(summary, new RegExp(`publications.${key}`))
  }
  assert.equal((summary.match(/class="(?:current )?bar(?: current)?"/g) ?? []).length, 30)
  assert.match(summary, /List products/)
  assert.match(summary, /New request/)
  assert.doesNotMatch(summary, /publications.allChanges/)
  assert.match(summary, /class="update"/)
  assert.doesNotMatch(summary, /class="publication-field"/)

  globalThis.publicationUi.changes = Array.from({length: 5}, (_, at) => ({sign: '~', method: 'GET', name: `Change ${at}`}))
  const many = await renderPage('summary')
  assert.match(many, /Change 3/)
  assert.doesNotMatch(many, /Change 4/)
  assert.match(many, /publications.allChanges · 5/)

  const versions = await renderPage('versions')
  assert.match(versions, /publications.onPage/)
  assert.match(versions, /publications.restore/)
  assert.match(versions, /Production|Stage/)

  const access = await renderPage('access')
  assert.equal((access.match(/class="publication-field"/g) ?? []).length, 1)
  assert.match(access, /publications.whoSees/)
  assert.match(access, /publications.copyLink/)

  const look = await renderPage('look')
  assert.equal((look.match(/class="publication-field"/g) ?? []).length, 1)
  assert.match(look, /publications.environment/)
  assert.equal((look.match(/class="(?:selected )?option-chip"/g) ?? []).length, 3)
  assert.match(look, /publications.showScripts/)
})

test('publication settings open on the collection selected by the share popover', async () => {
  const first = {...live, collectionId: 'first', status: 'active', url: 'https://share.example.com/first'}
  const chosen = {...live, collectionId: 'chosen', status: 'active', url: 'https://share.example.com/chosen'}
  setup(chosen)
  globalThis.publicationUi.pages = [first, chosen]
  globalThis.publicationUi.selectedCollection = 'chosen'
  const html = await renderToString(createSSRApp(PublicationsPage))
  assert.match(html, /share.example.com\/chosen/)
  assert.doesNotMatch(html, /share.example.com\/first/)
})

test('a reader sees publication settings and history without write actions', async () => {
  const page = {...live, collectionId: 'collection', status: 'active', canManage: false}
  setup(page, [{sign: '~', method: 'GET', name: 'Changed'}])
  globalThis.publicationUi.pages = [page]
  assert.match(await renderPage('access'), /class="field-value" disabled/)
  for (const section of ['summary', 'versions', 'access', 'look']) {
    assert.doesNotMatch(await renderPage(section), /publications.restore|publications.unpublish|class="update"/)
  }
})

test('a locally queued takedown cannot offer version restoration', async () => {
  const page = {...live, collectionId: 'collection', status: 'active', pendingUnpublish: true}
  setup(page)
  globalThis.publicationUi.pages = [page]
  const html = await renderToString(createSSRApp(PublicationsPage))
  assert.match(html, /publications.emptyTitle/)
  assert.doesNotMatch(html, /publications.restore|publications.sectionSummary/)
})

test('a live popover offers quick access and links to settings without duplicating the settings page', async () => {
  setup(live, [{sign: '~', method: 'GET', name: 'Updated request'}])
  const html = await render()
  assert.equal((html.match(/class="(?:quick )?publication-field(?: quick)?"/g) ?? []).length, 1)
  assert.doesNotMatch(html, /option-chip|publications.environment|publications.showDocs|publications.showExamples|chg-row/)
  assert.match(html, /publications.publicationSettings/)
  assert.doesNotMatch(html, /publications.showTryIt/)
  assert.match(html, /publications.update/)
  assert.doesNotMatch(html, /publications.showScripts/)
  assert.match(html, /share.example.com\/page/)
})

test('an existing password page can update without retyping its password and offers a separate password save', async () => {
  setup({...live, visibility: 'password'}, [{sign: '~', method: 'GET', name: 'Changed'}])
  const html = await render()
  assert.match(html, /placeholder="publications.passwordUnavailable"/)
  const button = html.match(/<button[^>]*class="action-row update"[^>]*>/)?.[0]
  assert.ok(button)
  assert.doesNotMatch(button, /disabled/)
  assert.match(html, /class="save-password" disabled/)
  assert.match(html, /publications.generatePassword/)
  assert.match(html, /publications.showPassword/)
})

test('saved passwords are masked in both publication editors and the popover offers copying', async () => {
  const page = {...live, collectionId: 'collection', visibility: 'password'}
  setup(page)
  globalThis.publicationUi.pages = [page]
  globalThis.publicationUi.password = 'locally-saved-password'
  globalThis.publicationUi.passwordChanged = false
  const popover = await render()
  for (const html of [popover, await renderPage('access')]) {
    const field = html.match(/<input[^>]*value="locally-saved-password"[^>]*>/)?.[0]
    assert.ok(field)
    assert.match(field, /type="password"/)
    assert.match(html, /class="save-password" disabled/)
  }
  assert.match(popover, /publications.copyPassword/)
})

test('a closed share popover cannot render the reset initial publication form', async () => {
  setup(live)
  globalThis.publicationUi.open = false
  globalThis.publicationUi.collection = ''
  globalThis.publicationUi.publication = null
  const html = await render()
  assert.match(html, /class="share-btn/)
  assert.doesNotMatch(html, /class="share-pop|publications.headline|draft-fields|quick-fields/)
})

test('the takedown dialog retains the page URL after the share popover closes', async () => {
  setup(live)
  globalThis.publicationUi.collection = ''
  globalThis.publicationUi.asking = 'collection'
  globalThis.publicationUi.preview = null
  const html = await renderToString(createSSRApp(UnpublishDialog))
  assert.match(html, /publications.unpublishBody:https:\/\/share.example.com\/page/)
  assert.match(html, /class="danger"/)
})
