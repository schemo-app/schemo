<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import BinaryBody from './BinaryBody.vue'
import HeaderTable from './HeaderTable.vue'
import ResponseActions from './ResponseActions.vue'
import ResponseBar from './ResponseBar.vue'
import ResponseBodyBar from './ResponseBodyBar.vue'
import ResponseReaders from './ResponseReaders.vue'
import ResponseSearch from './ResponseSearch.vue'
import SentRequest from './SentRequest.vue'
import Icon from '../ui/Icon.vue'
import TabText from '../ui/TabText.vue'
import IconButton from '../ui/IconButton.vue'
import { TabsRoot as Tabs, TabsContent } from 'reka-ui'
import TabsList from '../ui/TabsList.vue'
import TabsTrigger from '../ui/TabsTrigger.vue'
import Segment from '../ui/Segment.vue'
import type { RecordView } from '../../lib/requestRecord'
import ResponseNodeBar from '../inspector/ResponseNodeBar.vue'
import CookiesTab from './CookiesTab.vue'
import KeepExamplePopover from './KeepExamplePopover.vue'
import TimingsTab from './TimingsTab.vue'
import ScriptsTab from './ScriptsTab.vue'
import type { RequestSource } from '../../lib/requestSource'
import { t } from '../../i18n'
import { useCommands } from '../../composables/useCommands'
import { useInspection } from '../../composables/useInspection'
import {
  useBodyFormatting,
  useResponseCopy,
  useResponseSearch,
  useResponseView,
  type SearchKind,
} from '../../composables/useResponseView'
import { useScriptRuns } from '../../composables/useScriptRuns'
import { responseNodeActions, responseNodeSelected, responseSearchable, searchResponse } from '../../lib/intents'
import { allResources, resourceMatchesQuery } from '../../lib/jsonapi'
import { prettyJson, prettyJsonText } from '../../lib/json'
import { tabBadge, type BodyView } from '../../lib/responseView'

// Where this pane is drawn: beside the command line, beside a captured request, or inside a
// collection card.
const {
  source = 'request',
  record,
  pane = null,
} = defineProps<{
  record: RecordView
  source?: 'request' | 'browser' | 'collection'
  pane?: RequestSource | null
}>()

// A captured browser request is not the request of the command line, so nothing there is kept up to
// date from it: the rule would be written on a request that did not make this response.
const captureHost = computed(() => (source === 'browser' ? null : pane))

// A card shows one response: there is no history behind it to walk and no command line to hand it
// to.
const hasHistory = computed(() => source !== 'collection')
const { matches, hint } = useCommands()

// The record, read: which readings it leaves and where a person can go from it.
const {
  activeTab,
  bodyView,
  reader,
  viewOptions,
  nodes,
  selected,
  collapsed,
  bodyInfo,
  toggleNode,
  selectPath,
  expandAll,
  collapseAll,
  tabLabels,
  tabs: availableTabs,
  keepReadingAvailable,
  doc,
  jsonValue,
  arrays,
  language,
  follow,
} = useResponseView(
  () => record,
  () => hasHistory.value,
  () => pane
)

const {
  canFormat,
  formattedBody,
  formatting,
  displayedBody,
  toggle: toggleFormatting,
  reset: resetFormatting,
} = useBodyFormatting({
  record: () => record,
  raw: () => activeTab.value === 'body' && reader.value === 'raw',
  language: () => language.value,
})

const { runs: scriptRuns, isLoading: runsLoading } = useScriptRuns(() => record.id)

const inspectable = computed(() => activeTab.value === 'body' && reader.value !== 'raw')
// The inspector reads the same JSON value as the tree, including how it resolves duplicate keys,
// but parsed again from the text: the tree's value has already rounded a large integer.
const inspectionBody = computed(() =>
  inspectable.value ? prettyJsonText(record.responseBody) ?? prettyJson(jsonValue.value) : ''
)
const inspection = useInspection(() => inspectionBody.value)
const { inlineReadings } = inspection

const highlightKey = ref<string | null>(null)
const nodeBar = useTemplateRef<InstanceType<typeof ResponseNodeBar>>('nodeBar')
const node = computed(() => {
  if (!inspectable.value) return null
  const view = inspection.node.value
  return view?.path === '$' ? null : view
})

// The view stays on the same reading when the response changes. Its selection belongs to the old body.
watch([() => record.id, () => record.responseBody, () => record.contentType], () => {
  resetFormatting()
  highlightKey.value = null
  inspection.reset()
  selectPath('$')
  keepReadingAvailable()
})

function highlightResource(key: string) {
  highlightKey.value = key
}

async function pickNode(path: string, event?: MouseEvent) {
  if (!inspectable.value || !(await inspection.pickPath(path))) return
  const picked = inspection.node.value
  if (!picked) return
  selectPath(picked.path)
  if (event) {
    await nextTick()
    if (node.value === picked) nodeBar.value?.openActions(event)
  }
}

function collapseTree() {
  inspection.clearSelection()
  collapseAll()
}

watch(() => pane, inspection.reset)
watch([() => pane, inspectable], () => {
  if (!inspectable.value) return
  if (selected.value !== '$' && inspection.node.value?.path !== selected.value) {
    void pickNode(selected.value)
  }
}, { immediate: true })

const showsTree = computed(() => activeTab.value === 'body' && reader.value === 'tree')
// A pane change can reset the inspector in the same update as a response change.
watch([() => pane, () => record.id, () => record.responseBody, () => record.contentType, showsTree], () => {
  if (showsTree.value) void inspection.loadInlineReadings()
}, { immediate: true, flush: 'post' })

responseNodeActions.on(() => nodeBar.value?.openActions())
watch(() => !!node.value, (available) => {
  responseNodeSelected.value = available
}, { immediate: true })
onBeforeUnmount(() => (responseNodeSelected.value = false))

function openResourceInBody(key: string) {
  highlightKey.value = key
  activeTab.value = 'body'
  bodyView.value = 'tree'
}

// What stands beside each label: how much the section holds, and, for the scripts, how many of the
// tests passed.
const tabItems = computed(() =>
  availableTabs.value.map((tab) => ({
    tab,
    label: tabLabels.value[tab],
    ...tabBadge(tab, record, scriptRuns.value),
  }))
)

// The readings and the search line are drawn by their own components: the search steps through
// the text reading's matches, focuses its own field, and the copy offers the map's exports.
const readers = useTemplateRef<InstanceType<typeof ResponseReaders>>('readers')
const search = useTemplateRef<InstanceType<typeof ResponseSearch>>('search')
const exportFormats = computed(() => readers.value?.schemaMap?.exportFormats ?? [])

// What the reader on screen found for the query: each one reports its own count. The text viewer
// counts through its stats, and a JSON:API tree is counted here, by the resources the query names.
const matchCount = ref(0)

function searchMatches(query: string): number {
  if (activeTab.value !== 'body' || reader.value !== 'tree' || !doc.value) return matchCount.value
  const needle = query.trim().toLowerCase()
  return allResources(doc.value).filter((resource) => resourceMatchesQuery(resource, needle)).length
}

// The body, the headers and the cookies have something to search; the timings and the scripts are
// numbers and a report, and the sent request is a snapshot of what went out.
const searchKind = computed<SearchKind | null>(() => {
  if (activeTab.value === 'headers' || activeTab.value === 'cookies') return 'list'
  if (activeTab.value !== 'body' || record.responseBinary) return null
  if (reader.value === 'table') return 'list'
  if (reader.value === 'raw') return 'text'
  return reader.value
})

// What the field says about itself: a JSON:API document is searched by its own words, and any other
// reader by a key or a value.
const searchPlaceholder = computed(() => {
  if (activeTab.value === 'body' && reader.value === 'table') return t('response.table.filter')
  if (activeTab.value === 'headers') return t('response.searchHeaders')
  if (activeTab.value === 'cookies') return t('response.searchCookies')
  if (searchKind.value === 'text') return t('response.text.searchPlaceholder')
  if (!doc.value) return t('response.searchGeneric')
  return searchKind.value === 'map' ? t('json.mapSearch') : t('response.searchPlaceholder')
})

const {
  query,
  searching,
  setStats: setTextStats,
  searchable,
  count: searchCount,
  open: openSearch,
  close: closeSearch,
  onKey: onSearchKey,
} = useResponseSearch({
  kind: () => searchKind.value,
  matches: searchMatches,
  textViewer: () => readers.value?.textViewer,
  field: () => search.value?.input,
})

const searchTitle = computed(() => {
  const shortcut = hint('find')
  return shortcut ? t('response.search', { shortcut }) : t('common.search')
})

// The menu's own row for this: the counter is what asks, and the flag is what the row reads — it
// stands false while no answer is on screen, so the row is never offered for nothing to search.
searchResponse.on(() => {
  if (searchable.value) openSearch()
})
watch(searchable, (on) => (responseSearchable.value = on), { immediate: true })
onBeforeUnmount(() => (responseSearchable.value = false))

// One button copies what the reading on screen shows; Cookies, Timings and Scripts have no single
// text, so none.
const { copied, copy, copyText, copyExport } = useResponseCopy({
  record: () => record,
  tab: () => activeTab.value,
  bodyText: () => displayedBody.value,
  exportText: (format) => readers.value?.schemaMap?.exportText(format),
})

const copyIsMenu = computed(() =>
  inspectable.value && (!!node.value || !!exportFormats.value.length)
)

async function copySelectedValue() {
  const picked = node.value
  if (!picked) return
  const value = await inspection.valueOf(picked)
  if (value !== null) await copy(value)
}

// An answer that came back empty says so; a cancelled or failed one already has its own banner.
const hintText = computed(() => {
  if (record.cancelled || record.error || record.responseBody || record.responseBinary) return ''
  return t('response.hintEmptyBody', { status: record.status })
})

function onWindowKeydown(e: KeyboardEvent) {
  // What searching the answer and the inspector are bound to comes from the registry.
  if (matches('inspector', e)) {
    if (node.value) {
      e.preventDefault()
      if (!e.repeat) nodeBar.value?.openActions()
    }
  } else if (matches('find', e) && searchable.value) {
    e.preventDefault()
    if (!e.repeat) openSearch()
  } else if (e.key === 'Escape' && searching.value && document.activeElement !== search.value?.input) {
    closeSearch()
  }
}

useEventListener(window, 'keydown', onWindowKeydown)
</script>

<template>
  <div class="resp">
    <div v-if="record.cancelled" class="resp-error">{{ t('response.cancelled') }}</div>
    <div v-else-if="record.error" class="resp-error">{{ t('response.error', { error: record.error }) }}</div>

    <Tabs v-model="activeTab" class="resp-tabs">
      <div class="tabs-row">
        <TabsList class="resp-strip">
          <TabsTrigger v-for="item in tabItems" :key="item.tab" :value="item.tab">
            <TabText>
              {{ item.label }}
              <span v-if="item.count" class="reading-tab-count" :class="{ failed: item.failed }">{{ item.count }}</span>
            </TabText>
          </TabsTrigger>
        </TabsList>
        <ResponseBar
          :record
          :searchable
          :searching
          :search-title="searchTitle"
          @toggle-search="searching ? closeSearch() : openSearch()"
        >
          <template #leading>
            <KeepExamplePopover v-if="activeTab === 'body'" :record :pane />
          </template>
          <ResponseActions
            :record
            :tab="activeTab"
            :copy-text="copyText"
            :copied="copied !== null"
            :copy-is-menu="copyIsMenu"
            :node-path="node?.path ?? null"
            :export-formats="exportFormats"
            :can-format="canFormat"
            :formatted="formattedBody !== null"
            :formatting
            @copy="copy"
            @copy-selected="copySelectedValue"
            @copy-export="copyExport"
            @format="toggleFormatting"
          />
        </ResponseBar>
      </div>

      <ResponseSearch
        v-if="searching"
        ref="search"
        v-model="query"
        :placeholder="searchPlaceholder"
        :count="searchCount"
        @keydown="onSearchKey"
        @close="closeSearch"
      />

      <div class="resp-main">
        <TabsContent class="resp-tab" value="body">
          <BinaryBody v-if="record.responseBinary" :key="record.id" :record />
          <!-- JSON arrays also have a table; other formats are read as text. -->
          <ResponseBodyBar v-else-if="viewOptions.length > 1" :info="!node && reader !== 'raw' ? bodyInfo : ''">
            <Segment
              class="flex-none"
              size="xs"
              :grow="false"
              :options="viewOptions"
              :value="reader"
              @pick="bodyView = $event as BodyView"
            />
            <ResponseNodeBar
              v-if="node"
              ref="nodeBar"
              :node
              :inspection
              :host="captureHost"
              :body="inspectionBody"
              :status="record.status"
              :can-follow="hasHistory"
              @pick="pickNode"
              @follow="follow"
            />
            <template v-if="!doc && reader === 'tree'" #actions>
              <IconButton
                variant="bare"
                size="xl"
                :hint="t('response.expandAll')"
                @click="expandAll"
              >
                <Icon name="ChevronsUpDown" :size="14" />
              </IconButton>
              <IconButton
                variant="bare"
                size="xl"
                :hint="t('response.collapseAll')"
                @click="collapseTree"
              >
                <Icon name="ChevronsDownUp" :size="14" />
              </IconButton>
            </template>
          </ResponseBodyBar>

          <ResponseReaders
            v-if="!record.responseBinary"
            ref="readers"
            v-model:matches="matchCount"
            :reader
            :doc
            :nodes
            :arrays
            :collapsed
            :selected
            :readings="inlineReadings"
            :highlight-key="highlightKey"
            :query
            :text="displayedBody"
            :language
            :url="record.url"
            :hint="hintText"
            @inspect="pickNode"
            @toggle="toggleNode"
            @highlight="highlightResource"
            @open-resource="openResourceInBody"
            @follow="follow"
            @stats="setTextStats"
          />
        </TabsContent>

        <TabsContent class="resp-tab" value="headers">
          <div class="resp-content resp-heads">
            <HeaderTable
              v-model:matches="matchCount"
              :headers="record.responseHeaders"
              :cookies="record.cookieWrites"
              :empty="t('response.noResponseHeaders')"
              :host="captureHost"
              :query
            />
          </div>
        </TabsContent>

        <TabsContent class="resp-tab" value="cookies">
          <div class="resp-content">
            <CookiesTab v-model:matches="matchCount" :record :host="captureHost" :query />
          </div>
        </TabsContent>

        <TabsContent class="resp-tab" value="timings">
          <div class="resp-content">
            <TimingsTab :record />
          </div>
        </TabsContent>

        <TabsContent class="resp-tab" value="scripts">
          <div class="resp-content">
            <ScriptsTab :runs="scriptRuns" :loading="runsLoading" />
          </div>
        </TabsContent>

        <TabsContent class="resp-tab" value="request">
          <div class="resp-content resp-pad resp-white">
            <p class="request-caption">{{ t('response.substitutedCaption') }}</p>
            <SentRequest :record />
          </div>
        </TabsContent>
      </div>
    </Tabs>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.resp {
  @apply flex flex-col h-full min-h-0 bg-bg;
}

.tabs-row {
  @apply flex items-stretch flex-none gap-0.5;
  box-sizing: content-box;
  height: 2.625rem;
  padding: 0 0.75rem;
}

.tabs-row :deep(.reading-strip) {
  @apply min-w-0;
  flex: 1 1 auto;
  overflow-x: auto;
  scrollbar-width: none;
}

.resp-strip {
  mask-image: linear-gradient(to right, #000 calc(100% - 28px), transparent);
}

.request-caption {
  @apply m-0 mb-3 text-12 text-text-tertiary;
}

.resp-error {
  @apply py-2.5 px-3 text-red bg-red-soft text-12;
}

.resp-tab {
  @apply flex-1 min-w-0 min-h-0 flex flex-col;
}

.resp-main {
  @apply flex flex-1 min-h-0;
}

.resp-tabs {
  @apply flex flex-col flex-1 min-h-0;
}

.resp-content {
  @apply flex-1 min-h-0 overflow-auto;
}

.resp-pad {
  @apply py-4.5 px-5 m-0;
}

.resp-heads {
  padding: 0.3125rem 1.25rem 1.25rem;
}

.resp-white {
  @apply bg-bg;
}
</style>
