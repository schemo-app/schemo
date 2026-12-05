<script setup lang="ts">
import { computed, defineAsyncComponent } from 'vue'
import { Protocol, RecordSource, TabKind } from '../../../bindings/schemo/internal/domain'
import { useTabsStore } from '../../stores/tabs'
import { useRecordsStore } from '../../stores/records'
import { useCollectionsStore } from '../../stores/collections'
import { contentOf } from '../../stores/content'
import { tabView } from '../../lib/tabView'
import { t } from '../../i18n'
import { useCommands } from '../../composables/useCommands'
import HistoryPage from '../history/HistoryPage.vue'
import WelcomePage from '../onboarding/WelcomePage.vue'
import CollectionPage from '../collections/CollectionPage.vue'
import RequestBuilder from '../request/RequestBuilder.vue'
import RequestShortcuts from '../request/RequestShortcuts.vue'
import CapturedRequestBar from '../response/CapturedRequestBar.vue'
import ResponseViewer from '../response/ResponseViewer.vue'
import ResponseSkeleton from '../response/ResponseSkeleton.vue'
import StreamLog from '../response/StreamLog.vue'
import { isLiveProtocol } from '../../lib/protocol'
import Spinner from '../ui/Spinner.vue'
import { focusUrlField } from '../../lib/intents'

// Pages a person opens now and then load with their first visit, not with the window.
const CapturePage = defineAsyncComponent(() => import('../history/CapturePage.vue'))
const PublicationsPage = defineAsyncComponent(() => import('../cloud/PublicationsPage.vue'))

const tabs = useTabsStore()
const records = useRecordsStore()
const collections = useCollectionsStore()

// The history and a request draw no title of their own: the heading the page is read by is the
// tab's name, as the strip shows it, and is there for assistive technology only.
const pageTitle = computed(() => {
  const tab = tabs.activeTab
  if (!tab || (tab.kind !== TabKind.TabKindHistory && tab.kind !== TabKind.TabKindRequest)) return ''
  const instance = contentOf(tab.id)
  const draft =
    instance && instance.kind === TabKind.TabKindRequest
      ? { method: instance.draft.method.value, url: instance.draft.url.value, protocol: instance.draft.protocol.value }
      : null
  return tabView(tab, { tree: collections.tree, records: records.records, draft }).title
})

const { hint } = useCommands()

const awaiting = computed(() => {
  const tab = tabs.activeTab
  if (tab?.kind !== TabKind.TabKindRequest) return false
  const instance = tabs.activeInstance
  if (!instance) return true
  if (tabs.pane?.record) return false
  return instance.reading.value
})

const responseSource = computed<'request' | 'browser' | 'collection'>(() => {
  const instance = tabs.activeInstance
  if (tabs.activeKind === TabKind.TabKindRequest && instance?.kind === TabKind.TabKindRequest) {
    if (instance.node.value) return 'collection'
  }
  const record = tabs.pane?.record
  if (record && record.source === RecordSource.SourceBrowser) return 'browser'
  return 'request'
})

const capturedRecord = computed(() =>
  responseSource.value === 'browser' ? (tabs.pane?.record ?? null) : null
)

const response = computed(() => {
  const pane = tabs.pane
  const record = pane?.record
  if (!pane || !record) return null
  return capturedRecord.value || (record.protocol ?? Protocol.$zero) === pane.protocol ? record : null
})

const showStream = computed(() => isLiveProtocol(tabs.pane?.protocol))

const requestExpanded = computed(() => {
  const pane = tabs.pane
  return !capturedRecord.value && !!pane?.nodeId &&
    (pane.openChip === 'docs' || pane.openChip === 'examples')
})

async function openCapturedInRequest() {
  const record = capturedRecord.value
  if (!record) return
  await tabs.editRecord(record.id)
  focusUrlField()
}
</script>

<template>
  <main class="work-area">
    <h1 v-if="pageTitle" class="sr-only">{{ pageTitle }}</h1>
    <WelcomePage v-if="tabs.activeKind === TabKind.TabKindWelcome" />
    <HistoryPage v-else-if="tabs.activeKind === TabKind.TabKindHistory" />
    <CapturePage v-else-if="tabs.activeKind === TabKind.TabKindCapture" />
    <CollectionPage v-else-if="tabs.activeKind === TabKind.TabKindCollections" :key="tabs.activeId" />
    <PublicationsPage v-else-if="tabs.activeKind === TabKind.TabKindPubs" />
    <template v-else-if="tabs.activeKind === TabKind.TabKindRequest">
      <CapturedRequestBar
        v-if="capturedRecord"
        :record="capturedRecord"
        :can-open="true"
        @open-in-request="openCapturedInRequest"
      />
      <RequestBuilder
        v-else-if="tabs.pane && (!awaiting || tabs.pane.draftId)"
        :key="tabs.activeTab?.draftId || tabs.activeId"
        :source="tabs.pane"
        :expanded="requestExpanded"
      />
      <div v-if="!requestExpanded" class="resp-zone">
        <div v-if="tabs.pane?.loading && !showStream" class="send-bar"><span></span></div>
        <StreamLog
          v-if="tabs.pane && showStream"
          :key="tabs.activeId"
          :protocol="tabs.pane.protocol"
          :record="tabs.pane.record"
          :attempt-id="tabs.pane.pendingSendId"
          :loading="tabs.pane.loading"
          @disconnect="tabs.pane.cancel()"
        />
        <ResponseViewer v-else-if="response" :record="response" :source="responseSource" :pane="tabs.pane" />
        <ResponseSkeleton v-else-if="tabs.pane?.loading" />
        <div v-else-if="!tabs.pane || awaiting" class="empty">
          <Spinner class="text-accent" />
        </div>
        <RequestShortcuts v-else :protocol="tabs.pane?.protocol" />
      </div>
    </template>
    <div v-else class="work-empty">
      <div class="work-empty-actions">
        <button type="button" class="work-empty-start" @click="tabs.newTab()">
          {{ t('tabs.empty.newTab') }} · {{ hint('newTab') }}
        </button>
        <button type="button" class="work-empty-history" @click="tabs.openHistory()">
          {{ t('tabs.empty.history') }} · {{ hint('history') }}
        </button>
      </div>
    </div>
  </main>
</template>

<style scoped>
@reference "../../style.css";

.work-area {
  @apply flex-1 min-w-0 min-h-0 flex flex-col bg-bg;
  position: relative;
  z-index: 5;
  --wails-draggable: no-drag;
}

.work-area > :last-child {
  @apply flex-1 min-h-0;
}

.work-area > .request-block:not(.request-block-expanded):has(.req-pane-wrap) {
  display: grid;
  grid-template-rows: auto auto minmax(0, 1fr);
  min-height: 0;
  max-height: 80%;
  max-height: round(down, 80%, 1px);
}

/* The answer sits on its own surface; inside it the page colour is that surface, so the views it
   holds (sticky heads, the raw text, timings) paint the same. */
.resp-zone {
  @apply relative flex flex-col min-h-0;
  --bg: var(--answer);
  background: var(--answer);
}

.resp-zone > :not(.send-bar) {
  @apply flex-1 min-h-0;
}

.send-bar {
  @apply absolute inset-x-0 top-0 overflow-hidden pointer-events-none;
  height: 2px;
  z-index: 2;
}

.send-bar span {
  position: absolute;
  top: 0;
  bottom: 0;
  inset-inline-start: 0;
  width: 34%;
  border-radius: 2px;
  background: var(--accent);
  animation: busy-bar 1.1s cubic-bezier(0.4, 0, 0.2, 1) infinite;
}


.work-area > .request-block-protocol:not(.request-block-expanded):has(.req-pane-wrap) {
  max-height: min(80%, calc(42% + 5.75rem));
}

.work-area > .request-block:has(.req-pane-wrap.default-height) {
  height: 50%;
  height: round(down, 50%, 1px);
}

.work-empty {
  @apply flex-1 flex flex-col items-center justify-center;
  gap: 0.875rem;
  color: var(--text-secondary);
}

.work-empty-actions {
  @apply flex;
  gap: 0.5rem;
}

.work-empty-actions button {
  @apply inline-flex items-center justify-center cursor-pointer whitespace-nowrap;
  height: 2rem;
  padding: 0 0.875rem;
  border: 0;
  border-radius: 0.5rem;
  font-family: inherit;
  font-size: inherit;
}

.work-empty-start {
  background: var(--accent);
  color: var(--accent-text);
  font-weight: 500;
}

.work-empty-history {
  background: var(--chip);
  color: var(--text);
}
</style>
