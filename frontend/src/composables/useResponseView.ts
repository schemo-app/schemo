import { computed } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import { isJsonNumber, parseExactJson } from '../lib/jsonNumber'
import { buildJsonTree, isContainer, type JsonNode } from '../lib/jsonTree'
import { isJsonApi } from '../lib/jsonapi'
import { viewerLanguage } from '../lib/viewerLanguage'
import { RecordSource, TabKind } from '../../bindings/schemo/internal/domain'
import { useTabsStore } from '../stores/tabs'
import { setViewState, viewState } from '../stores/content'
import type { RequestSource } from '../lib/requestSource'
import { t } from '../i18n'
import type { BodyView, ResponseTab } from '../lib/responseView'
import { protocolOf } from '../lib/protocol'

// The record, read: how its body is understood, which readings that leaves, where a person can go
// from it. `canNavigate` is false in a collection card — one response, no history, no command line.
export function useResponseView(
  record: () => RecordView,
  canNavigate: () => boolean,
  pane: () => RequestSource | null
) {
  const strip = useTabsStore()

  const parsed = computed(() => parseExactJson(record().responseBody))
  const isJson = computed(() => parsed.value.ok)
  const jsonValue = computed(() => parsed.value.value)
  const structured = computed(() =>
    jsonValue.value !== null && typeof jsonValue.value === 'object' && !isJsonNumber(jsonValue.value)
  )
  const doc = computed(() =>
    isJsonApi(jsonValue.value) ? jsonValue.value : null
  )

  const language = computed(() => viewerLanguage(record().contentType, record().responseBody, isJson.value))

  const nodes = computed<ReadonlyMap<string, JsonNode>>(() =>
    structured.value ? buildJsonTree(jsonValue.value) : new Map()
  )
  const arrays = computed(() => [...nodes.value.values()].filter(node => node.kind === 'array'))

  // Which reading is on screen outlives the component: it is the tab's, like the chip a request pane
  // is open on, so switching tabs and coming back shows what was left.
  const activeTab = computed<ResponseTab>({
    get: () => viewState(pane()).tab,
    set: (tab) => setViewState(pane(), { tab }),
  })

  const bodyView = computed<BodyView>({
    get: () => viewState(pane()).bodyView,
    set: (bodyView) => setViewState(pane(), { bodyView }),
  })

  const selected = computed(() => viewState(pane()).selPath)
  const collapsed = computed(() => viewState(pane()).collapsed)

  const tabLabels = computed<Record<ResponseTab, string>>(() => ({
    body: t('response.tabs.body'),
    headers: t(protocolOf(record().protocol).responseHeaders ?? 'response.tabs.headers'),
    cookies: t('response.tabs.cookies'),
    timings: t('response.tabs.timings'),
    scripts: t('response.tabs.scripts'),
    request: t('response.tabs.request'),
  }))

  // The one place that decides which readings exist — the tab bar and the fallback both read it.
  const tabs = computed<ResponseTab[]>(() => {
    const list: ResponseTab[] = ['body', 'headers']
    // A request this app sent always has an answer; a captured one usually has none.
    if (!protocolOf(record().protocol).responseHeaders &&
      (record().source === RecordSource.SourceManual || record().cookieWrites.length > 0)) {
      list.push('cookies')
    }
    list.push('timings')
    // Only a record of this app's own can carry a report; a captured one has none.
    if (record().source === RecordSource.SourceManual) list.push('scripts')
    // A captured record has no command line above the viewer, so its request tab stays.
    if (record().source === RecordSource.SourceBrowser) list.push('request')
    return list
  })

  /** JSON arrays also have a table; a body that is not JSON has only its text. */
  const views = computed<BodyView[]>(() => {
    if (!structured.value) return ['raw']
    return arrays.value.length ? ['tree', 'raw', 'map', 'table'] : ['tree', 'raw', 'map']
  })

  const reader = computed(() =>
    views.value.includes(bodyView.value) ? bodyView.value : views.value[0]
  )
  const viewOptions = computed(() =>
    views.value.map((value) => ({ value, label: t(`response.views.${value}`) }))
  )

  // The tab being read is kept between records; only a reading the record has no room for moves —
  // and a body that is not JSON is read as text, whatever was on screen before it.
  function keepReadingAvailable() {
    if (!tabs.value.includes(activeTab.value)) activeTab.value = 'body'
    if (structured.value && bodyView.value !== reader.value) bodyView.value = reader.value
  }

  // What the body is, in one line beside the reading: what it holds, and of how many parts.
  const bodyInfo = computed(() => {
    const root = nodes.value.get('$')
    if (!root) return ''
    const held =
      root.kind === 'array'
        ? t('response.jsonItems', root.children.length)
        : t('response.jsonFields', root.children.length)
    return `JSON · ${held} · ${t('response.jsonNodes', nodes.value.size - 1)}`
  })

  function toggleNode(path: string) {
    const current = viewState(pane()).collapsed
    setViewState(pane(), { collapsed: { ...current, [path]: !current[path] } })
  }

  /** Unfolds every branch a node stands in. */
  function revealNode(path: string) {
    const folded = { ...viewState(pane()).collapsed }
    let hidden = false
    for (let at = nodes.value.get(path)?.parent; at; at = nodes.value.get(at)?.parent) {
      hidden ||= folded[at]
      delete folded[at]
    }
    if (hidden) setViewState(pane(), { collapsed: folded })
  }

  function selectPath(path: string) {
    setViewState(pane(), { selPath: path })
  }

  function expandAll() {
    setViewState(pane(), { collapsed: {} })
  }

  // Folding everything back leaves the root: the one node every document has.
  function collapseAll() {
    const folded: Record<string, boolean> = {}
    for (const node of nodes.value.values()) {
      if (node.path !== '$' && isContainer(node.kind)) folded[node.path] = true
    }
    setViewState(pane(), { collapsed: folded, selPath: '$' })
  }

  // A plain GET with what the tab's request is asked with; the answer lands in the same tab.
  function follow(url: string) {
    if (!url || !canNavigate()) return
    const instance = strip.activeInstance
    if (instance?.kind === TabKind.TabKindRequest) {
      void instance.draft.follow(url)
    }
  }

  return {
    activeTab,
    bodyView,
    reader,
    viewOptions,
    selected,
    collapsed,
    nodes,
    arrays,
    jsonValue,
    bodyInfo,
    toggleNode,
    revealNode,
    selectPath,
    expandAll,
    collapseAll,
    tabLabels,
    tabs,
    keepReadingAvailable,
    doc,
    language,
    follow,
  }
}
