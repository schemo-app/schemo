import { computed, ref, watch, nextTick } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import { tryParseJson, unescapeJsonUnicode } from '../lib/json'
import { buildJsonTree, isContainer, type JsonNode } from '../lib/jsonTree'
import { isJsonApi } from '../lib/jsonapi'
import { viewerLanguage, type ViewerLanguage } from '../lib/viewerLanguage'
import { RecordSource, TabKind } from '../../bindings/schemo/internal/domain'
import { useTabsStore } from '../stores/tabs'
import { useRecordsStore } from '../stores/records'
import { useCookiesStore } from '../stores/cookies'
import { setViewState, viewState } from '../stores/content'
import type { RequestSource } from '../lib/requestSource'
import { t } from '../i18n'
import { callOrToast, runOrToast } from '../lib/calls'
import { formatResponse, responseParser } from '../lib/responseFormat'
import { useIndent } from './useIndent'
import { touchedJar } from '../lib/responseCookies'
import { History } from '../../bindings/schemo/internal/request'
import { useCopyFeedback } from './useCopyFeedback'
import type { BodyView, ResponseTab } from '../lib/responseView'
import { protocolOf } from '../lib/protocol'
import { isComposing } from '../lib/keys'

// The record, read: how its body is understood, which readings that leaves, where a person can go
// from it. `canNavigate` is false in a collection card — one response, no history, no command line.
export function useResponseView(
  record: () => RecordView,
  canNavigate: () => boolean,
  pane: () => RequestSource | null
) {
  const strip = useTabsStore()

  const parsed = computed(() => tryParseJson(record().responseBody))
  const isJson = computed(() => parsed.value.ok)
  const jsonValue = computed(() => parsed.value.value)
  const structured = computed(() => jsonValue.value !== null && typeof jsonValue.value === 'object')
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

  // A plain GET with the headers that worked last time; the record is already masked. The answer
  // lands in the tab the person is reading — the viewer is that tab's.
  function follow(url: string) {
    if (!url || !canNavigate()) return
    const instance = strip.activeInstance
    if (instance?.kind === TabKind.TabKindRequest) {
      void instance.draft.startSeed({ method: 'GET', url, headers: record().requestHeaders, body: '' })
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

// The raw reader's "format" toggle: a pretty-printed copy of the body, dropped when the body changes.
export function useBodyFormatting(opts: {
  record: () => RecordView
  raw: () => boolean
  language: () => ViewerLanguage
}) {
  const { indent } = useIndent()
  const parser = computed(() => responseParser(opts.record().contentType, opts.language()))
  const canFormat = computed(() => opts.raw() && !!parser.value && !!opts.record().responseBody.trim())
  const formattedBody = ref<string | null>(null)
  const formatting = ref(false)
  // Answers to an older toggle are dropped once the body or the toggle has moved on.
  let request = 0
  const displayedBody = computed(() => {
    const body = opts.raw() ? formattedBody.value ?? opts.record().responseBody : opts.record().responseBody
    return opts.language() === 'json' ? unescapeJsonUnicode(body) : body
  })

  async function toggle() {
    const selectedParser = parser.value
    if (!selectedParser || formatting.value) return
    if (formattedBody.value !== null) {
      formattedBody.value = null
      return
    }
    const asked = ++request
    formatting.value = true
    const text = await callOrToast(
      formatResponse(opts.record().responseBody, selectedParser, indent.value),
      'response.raw.formatFailed'
    )
    if (asked !== request) return
    formatting.value = false
    if (text !== undefined) formattedBody.value = text
  }

  function reset() {
    request++
    formattedBody.value = null
    formatting.value = false
  }

  return { canFormat, formattedBody, formatting, displayedBody, toggle, reset }
}

// The cookies a response wrote: undoing them reverts the jar and clears the record's claim, so the
// tab redraws what the record now says; the manager opens on the address the answer came from.
export function useResponseCookies(record: () => RecordView) {
  const records = useRecordsStore()
  const cookies = useCookiesStore()
  const undoing = ref(false)
  const touched = computed(() => touchedJar(record().cookieWrites))

  async function undo() {
    undoing.value = true
    const ok = await runOrToast(History.UndoCookieWrites(record().id), 'cookies.undoFailed')
    undoing.value = false
    if (ok) await records.refresh(record().id)
  }

  // The manager opens on the address this answer went to, not on the one it was last left on.
  function openManager() {
    void cookies.openManager(record().url)
  }

  return { touched, undoing, undo, openManager }
}

// What the row's copy button copies, reading by reading. Cookies, Timings and Scripts have no
// single text, so the answer there is null and the button is not drawn.
export function useResponseCopy(opts: {
  record: () => RecordView
  tab: () => ResponseTab
  bodyText: () => string
  exportText: (format: string) => string | undefined
}) {
  const { copied, copy } = useCopyFeedback()

  const sentText = computed(() => {
    const record = opts.record()
    return [
      `${record.method} ${record.url}`,
      ...record.requestHeaders.map((requestHeader) => `${requestHeader.name}: ${requestHeader.value}`),
      ...(record.requestBody ? ['', record.requestBody] : []),
    ].join('\n')
  })

  const copyText = computed<string | null>(() => {
    switch (opts.tab()) {
      case 'body':
        return opts.record().responseBinary ? null : opts.bodyText()
      case 'headers':
        return opts
          .record()
          .responseHeaders.map((responseHeader) => `${responseHeader.name}: ${responseHeader.value}`)
          .join('\n')
      case 'request':
        return sentText.value
      default:
        return null
    }
  })

  async function copyExport(format: string) {
    const text = opts.exportText(format)
    if (text) await copy(text)
  }

  return { copied, copy, copyText, copyExport }
}

/** What the search is looking at. */
export type SearchKind = 'tree' | 'text' | 'map' | 'list'

/** A text viewer's steps through its matches. */
export type TextViewer = { next: () => void; prev: () => void }

// The search of the response row: one query and one field for every reading that has something to
// search. A reading with nothing to search closes the field.
export function useResponseSearch(opts: {
  kind: () => SearchKind | null
  /** How many the tree, the map or the list on screen found for the query — the text counts its own. */
  matches: (query: string) => number
  textViewer: () => TextViewer | null | undefined
  /** The search field once it is drawn: opening the search focuses it. */
  field: () => HTMLInputElement | null | undefined
}) {
  const query = ref('')
  const searching = ref(false)
  // How many the text viewer found and which one is selected.
  const stats = ref({ count: 0, index: 0 })

  function setStats(next: { count: number; index: number }) {
    stats.value = next
  }

  const searchable = computed(() => opts.kind() !== null)

  // Beside the field: what the query left, or which match of the text is selected.
  const count = computed(() => {
    if (!query.value.trim()) return ''
    switch (opts.kind()) {
      case 'tree':
      case 'map':
      case 'list':
        return t('response.searchFound', { n: opts.matches(query.value) })
      case 'text':
        return stats.value.count
          ? `${stats.value.index + 1} / ${stats.value.count}`
          : t('response.text.noMatches')
      default:
        return ''
    }
  })

  function open() {
    searching.value = true
    void nextTick(() => opts.field()?.focus())
  }

  function close() {
    searching.value = false
    query.value = ''
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      close()
    } else if (e.key === 'Enter' && !isComposing(e) && opts.kind() === 'text') {
      e.preventDefault()
      if (e.shiftKey) opts.textViewer()?.prev()
      else opts.textViewer()?.next()
    }
  }

  // A reading with nothing to search closes the field.
  watch(() => opts.kind(), () => {
    if (!searchable.value) close()
  })

  return { query, searching, setStats, searchable, count, open, close, onKey }
}
