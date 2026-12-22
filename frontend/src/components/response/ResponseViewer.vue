<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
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
import { hasAnswer, type RecordView } from '../../lib/requestRecord'
import ResponseNodeBar from '../inspector/ResponseNodeBar.vue'
import CookiesTab from './CookiesTab.vue'
import FailureNotice from './FailureNotice.vue'
import KeepExamplePopover from './KeepExamplePopover.vue'
import TimingsTab from './TimingsTab.vue'
import ScriptsTab from './ScriptsTab.vue'
import type { RequestSource } from '../../lib/requestSource'
import { t } from '../../i18n'
import { useCommands } from '../../composables/useCommands'
import { useResponseView } from '../../composables/useResponseView'
import { useBodyFormatting } from '../../composables/useBodyFormatting'
import { useResponseCopy } from '../../composables/useResponseCopy'
import { useResponseFinder } from '../../composables/useResponseFinder'
import { useResponseInspector } from '../../composables/useResponseInspector'
import { useScriptRuns } from '../../composables/useScriptRuns'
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
const { matches } = useCommands()

// The record, read: which readings it leaves and where a person can go from it.
const view = useResponseView(
  () => record,
  () => hasHistory.value,
  () => pane
)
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
  revealNode,
  expandAll,
  tabLabels,
  tabs: availableTabs,
  doc,
  arrays,
  language,
  follow,
} = view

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

// Without an answer there is no body: nothing to read, search or keep.
const answered = computed(() => hasAnswer(record))

const { runs: scriptRuns, isLoading: runsLoading } = useScriptRuns(() => record.id)

// A JSON:API resource the overview pointed at, marked in the tree until the response changes.
const highlightKey = ref<string | null>(null)
const nodeBar = useTemplateRef<InstanceType<typeof ResponseNodeBar>>('nodeBar')
const {
  inspection,
  inspectable,
  body: inspectionBody,
  node,
  inlineReadings,
  pickNode,
  collapseTree,
} = useResponseInspector({
  record: () => record,
  pane: () => pane,
  view,
  nodeBar: () => nodeBar.value,
  onResponseChange: () => {
    resetFormatting()
    highlightKey.value = null
  },
})

function highlightResource(key: string) {
  highlightKey.value = key
}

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
// the reading's matches, focuses its own field, and the copy offers the map's exports.
const readers = useTemplateRef<InstanceType<typeof ResponseReaders>>('readers')
const search = useTemplateRef<InstanceType<typeof ResponseSearch>>('search')
const exportFormats = computed(() => readers.value?.schemaMap?.exportFormats ?? [])

const {
  query,
  searching,
  setStats: setTextStats,
  searchable,
  count: searchCount,
  open: openSearch,
  close: closeSearch,
  onKey: onSearchKey,
  matchCount,
  placeholder: searchPlaceholder,
  title: searchTitle,
} = useResponseFinder({
  record: () => record,
  view,
  stepper: () => readers.value?.stepper,
  field: () => search.value?.input,
})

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
    e.preventDefault()
    closeSearch()
  }
}

useEventListener(window, 'keydown', onWindowKeydown)
</script>

<template>
  <div class="resp">
    <div v-if="record.cancelled" class="resp-error">{{ t('response.cancelled') }}</div>
    <FailureNotice v-else :record class="resp-error" />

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
          :searchable="searchable && (answered || activeTab !== 'body')"
          :searching
          :search-title="searchTitle"
          @toggle-search="searching ? closeSearch() : openSearch()"
        >
          <template #leading>
            <KeepExamplePopover v-if="activeTab === 'body' && answered" :record :pane />
          </template>
          <ResponseActions
            v-if="answered || activeTab !== 'body'"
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
                size="bar"
                :hint="t('response.expandAll')"
                @click="expandAll"
              >
                <Icon name="ChevronsUpDown" :size="14" />
              </IconButton>
              <IconButton
                variant="bare"
                size="bar"
                :hint="t('response.collapseAll')"
                @click="collapseTree"
              >
                <Icon name="ChevronsDownUp" :size="14" />
              </IconButton>
            </template>
          </ResponseBodyBar>

          <ResponseReaders
            v-if="!record.responseBinary && answered"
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
            @reveal="revealNode"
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
  @apply flex items-center min-h-9 py-1 px-3 text-red bg-red-soft text-12;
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
