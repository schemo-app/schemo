<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue'
import { RecordSource, type Record as RequestRecord } from '../../../bindings/schemo/internal/domain'
import { History } from '../../../bindings/schemo/internal/request'
import { callOrToast } from '../../lib/calls'
import { useCaptureStore } from '../../stores/capture'
import { useRecordsStore } from '../../stores/records'
import { useWorkspacesStore } from '../../stores/workspaces'
import { useWorkspaceTeam } from '../../composables/useWorkspaceTeam'
import { methodInkClass, metaLine } from '../../lib/format'
import { protocolOf, requestLabel } from '../../lib/protocol'
import { groupLabel, tabKeyOf } from '../../lib/recordTabs'
import { durationLabel, isSlow, recordSize } from '../../lib/requestRecord'
import { daysAgo, formatClock, t, type MessageKey } from '../../i18n'
import { useHarExport } from '../../composables/useHarExport'
import { useLoadOlder } from '../../composables/useLoadOlder'
import { useRecordFilter } from '../../composables/useRecordFilter'
import { useToast } from '../../composables/useToast'
import Icon from '../ui/Icon.vue'
import Segment from '../ui/Segment.vue'
import StatusBadge from '../ui/StatusBadge.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger } from 'reka-ui'

const records = useRecordsStore()
const capture = useCaptureStore()
const workspaces = useWorkspacesStore()
const workspace = computed(() => workspaces.active)
const workspaceKind = computed(() => workspace.value?.kind ?? '')
const showSender = computed(() => workspaceKind.value === 'team')
const { team } = useWorkspaceTeam(workspace, workspaceKind)
const senders = computed(() => {
  const members = team.value?.workspaceId === workspace.value?.id ? team.value?.members ?? [] : []
  return new Map(members.map(member => [member.userId, member]))
})

function senderName(record: RequestRecord): string {
  const member = senders.value.get(record.senderId ?? '')
  return member?.name?.trim() || member?.email || t('history.unknownSender')
}
const toast = useToast()
const { exportHar } = useHarExport(() => records.sessionFilter)
const { loadIfNearEnd } = useLoadOlder()

type Source = typeof records.historySource
type ClearMessage = 'clearedShown' | 'clearedOlder'

const clearOpen = ref(false)

const scrollEl = useTemplateRef<HTMLElement>('scrollEl')

const sourceLabels = {
  all: 'history.filterAll',
  manual: 'history.filterManual',
  browser: 'history.filterBrowser',
  mcp: 'history.filterMcp',
} as const satisfies Record<Source, MessageKey>

const sources = computed(() =>
  (Object.keys(sourceLabels) as Source[]).map((value) => ({ value, label: t(sourceLabels[value]) })),
)

function sourceOf(record: RequestRecord): Exclude<Source, 'all'> {
  if (record.agent) return 'mcp'
  return record.source === RecordSource.SourceBrowser ? 'browser' : 'manual'
}

function failedWithoutStatus(record: RequestRecord): boolean {
  return !!record.error && !(protocolOf(record.protocol).status && record.statusText)
}

const { errorCount, slowCount, rows, groups, toggleRepeat, collapseRepeats } = useRecordFilter({
  records: () => records.records,
  query: () => records.historyQuery,
  errorsOnly: () => records.historyErrorsOnly,
  slowOnly: () => records.historySlowOnly,
  keep: record =>
    (records.historySource === 'all' || sourceOf(record) === records.historySource) &&
    (!records.sessionFilter || tabKeyOf(record) === records.sessionFilter),
})

const count = computed(() =>
  rows.value.length === records.records.length
    ? t('history.requestsN', { n: rows.value.length })
    : t('history.countOf', {
      shown: rows.value.length,
      total: records.records.length,
    }),
)

const hidden = computed(() => records.records.length - rows.value.length)

const older = computed(() =>
    records.records.filter((record) => daysAgo(record.startedAt) > 0),
)

const sessionGroup = computed(() => {
  const session = records.sessionFilter

  return session
      ? capture.sessions.find((group) => group.key === session)
      : undefined
})

const sessionTitle = computed(() =>
    sessionGroup.value ? groupLabel(sessionGroup.value) : '',
)

const selectedTab = computed(() => sessionGroup.value?.tab)
const recording = computed(() => selectedTab.value ? !selectedTab.value.paused : capture.recording)
const showCapture = computed(() =>
  capture.connected && (records.sessionFilter ? !!selectedTab.value : capture.recording),
)
const captureAction = computed(() => {
  if (!records.sessionFilter) return t('capture.pauseAll')
  return recording.value ? t('history.pause') : t('history.resume')
})

const liveLine = computed(() => {
  const parts: string[] = []

  if (sessionGroup.value) parts.push(groupLabel(sessionGroup.value))
  if (capture.browser) parts.push(capture.browser)

  if (records.sessionFilter) {
    parts.push(t('history.requestsN', { n: sessionGroup.value?.items.length ?? 0 }))
  } else {
    parts.push(t('capture.recordingTabs', {
      active: capture.tabList.filter(tab => !tab.paused).length,
      total: capture.tabList.length,
    }))
  }

  return metaLine(...parts)
})

const sourceIcons = { manual: 'MousePointer2', browser: 'Globe', mcp: 'Asterisk' } as const

function sourceText(record: RequestRecord): string {
  if (record.agent) return t('history.sourceAgent', { agent: record.agent })
  return t(sourceLabels[sourceOf(record)])
}

// A plain click selects the preview; Cmd/Ctrl-click opens a separate tab.
function select(id: string, event: MouseEvent) {
  void records.selectRecord(id, event.metaKey || event.ctrlKey)
}

// The store tells the person when the rows could not be deleted, so only a deletion that happened
// is announced here.
async function clearRecords(ids: string[], message: ClearMessage) {
  if (!ids.length) return

  if (await records.clearRecords(ids)) {
    toast.show(t(`history.${message}`, { n: ids.length }))
  }
}

function clearShown() {
  return clearRecords(
      rows.value.map((record) => record.id),
      'clearedShown',
  )
}

function clearOlder() {
  return clearRecords(
      older.value.map((record) => record.id),
      'clearedOlder',
  )
}

async function clearAll() {
  const removed = await callOrToast(History.ClearAll(), 'history.clearFailed')

  if (removed !== undefined) toast.show(t('history.clearedAll', { n: removed }))
}

const onScroll = () => loadIfNearEnd(scrollEl.value)

// Filters and collapsed runs can leave no scrollbar even when older records are available.
onMounted(onScroll)
watch(groups, onScroll, { flush: 'post' })
watch(() => [
  records.historyQuery, records.historySource, records.sessionFilter,
  records.historyErrorsOnly, records.historySlowOnly,
], () => {
  if (scrollEl.value) scrollEl.value.scrollTop = 0
})
watch(() => records.workspaceId, collapseRepeats)
</script>

<template>
  <div class="history-page" :class="{ 'with-sender': showSender }">
    <div class="hist-bar">
      <div class="hist-search">
        <Icon name="Search" :size="12" class="shrink-0" />
        <input
            v-model="records.historyQuery"
            class="hist-search-input"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            :placeholder="t('history.filterPlaceholder')"
            :aria-label="t('history.filterPlaceholder')"
        />
      </div>

      <Segment
          class="hist-seg"
          size="md"
          variant="toolbar"
          :grow="false"
          :options="sources"
          :value="records.historySource"
          @pick="records.historySource = $event as Source"
      />

      <div class="hist-quick-filters">
        <button
          type="button"
          class="hist-quick"
          :class="{ muted: !errorCount }"
          :aria-pressed="records.historyErrorsOnly"
          :title="t('history.errorsHint')"
          @click="records.historyErrorsOnly = !records.historyErrorsOnly"
        >
          <span class="hist-quick-dot error"></span>
          {{ t('history.errors') }}
          <span class="hist-quick-count">{{ errorCount }}</span>
        </button>
        <button
          type="button"
          class="hist-quick"
          :class="{ muted: !slowCount }"
          :aria-pressed="records.historySlowOnly"
          :title="t('history.slowHint')"
          @click="records.historySlowOnly = !records.historySlowOnly"
        >
          <span class="hist-quick-dot slow"></span>
          {{ t('history.slow') }}
          <span class="hist-quick-count">{{ slowCount }}</span>
        </button>
      </div>

      <div class="hist-actions">
        <span class="hist-count">{{ count }}</span>
        <DropdownMenu v-model:open="clearOpen">
          <DropdownMenuTrigger as-child>
            <button
                type="button"
                class="hist-clear"
                :class="{ open: clearOpen }"
                :disabled="records.records.length === 0"
                :title="t('history.clearTitle')"
                :aria-label="t('history.clearTitle')"
            >
              <Icon name="Trash2" :size="14" />
            </button>
          </DropdownMenuTrigger>

          <DropdownMenuContent align="end" :side-offset="6">
            <div class="hist-menu-head">{{ t('history.clearHead') }}</div>

            <DropdownMenuItem
                v-if="rows.length && hidden"
                class="hist-menu-item"
                @select="clearShown"
            >
              <span>{{ t('history.clearShown') }}</span>
              <span class="hist-menu-count">{{ rows.length }}</span>
            </DropdownMenuItem>

            <DropdownMenuItem
                v-if="older.length"
                class="hist-menu-item"
                @select="clearOlder"
            >
              <span>{{ t('history.clearOlder') }}</span>
              <span class="hist-menu-count">{{ older.length }}</span>
            </DropdownMenuItem>

            <DropdownMenuSeparator
                v-if="(rows.length && hidden) || older.length"
                class="hist-menu-sep"
            />

            <DropdownMenuItem class="hist-menu-item danger" @select="clearAll">
              <span>{{ t('history.clearAll') }}</span>
              <span class="hist-menu-count">{{ records.records.length }}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <span v-if="sessionGroup" class="hist-chip">
          <span class="hist-chip-text">
            {{ t('history.session', { title: sessionTitle }) }}
          </span>
          <button
            type="button"
            class="hist-chip-x"
            :aria-label="t('history.session', { title: sessionTitle })"
            @click="records.clearSession()"
          >
            <Icon name="X" :size="9" :stroke-width="3" />
          </button>
        </span>
      </div>
    </div>

    <div v-if="showCapture" class="hist-rec" :class="{ paused: !recording }">
      <span class="hist-rec-dot"></span>
      <span class="hist-rec-title">{{ recording ? t('history.recording') : t('history.paused') }}</span>
      <span class="hist-rec-line">{{ liveLine }}</span>
      <button
        type="button"
        class="hist-rec-btn"
        @click="capture.toggle(records.sessionFilter || undefined)"
      >
        {{ captureAction }}
      </button>
      <button type="button" class="hist-rec-btn" @click="exportHar()">
        {{ t('files.exportHar') }}
      </button>
    </div>

    <div ref="scrollEl" class="hist-scroll" @scroll.passive="onScroll">
      <template v-for="group in groups" :key="group.day">
        <div class="hist-group">
          <span>{{ group.label }}</span>
          <span>· {{ group.count }}</span>
        </div>

        <button
          v-for="row in group.rows"
          :key="row.repeatCount ? `repeat:${row.record.id}` : row.record.id"
          type="button"
          class="hist-row"
          :class="{ indented: row.indented }"
          :aria-expanded="row.repeatCount ? row.expanded : undefined"
          @click="row.repeatCount ? toggleRepeat(row.record.id) : select(row.record.id, $event)"
        >
          <span class="hist-method" :class="methodInkClass(requestLabel(row.record))">
            {{ requestLabel(row.record) }}
          </span>

          <span class="hist-addr">
            <span class="hist-url" :title="row.repeatCount ? undefined : row.record.url">
              <span class="hist-host">{{ row.host }}</span>{{ row.path === '/' ? '' : row.path }}
            </span>
            <span v-if="row.record.operation" class="hist-operation" :title="row.record.operation">
              {{ row.record.operation }}
            </span>
            <span
              v-if="row.repeatCount"
              class="hist-repeat"
              :title="row.expanded ? t('history.collapseRepeated') : t('history.showRepeated', { n: row.repeatCount })"
            >
              ×{{ row.repeatCount }}
              <Icon name="ChevronRight" :size="9" :stroke-width="3" :class="{ expanded: row.expanded }" />
            </span>
          </span>

          <span class="hist-status">
            <StatusBadge
              :status="row.record.status" :protocol="row.record.protocol" :failed="failedWithoutStatus(row.record)"
              :status-text="row.record.statusText" :title="row.record.statusText"
            />
          </span>

          <span class="hist-metrics">
            <span v-if="!row.expanded" :class="{ slow: !row.repeatCount && isSlow(row.record) }">
              {{ durationLabel(row.record) }}
            </span>
            <span v-if="!row.repeatCount && !row.record.active && recordSize(row.record)" class="hist-size">
              · {{ recordSize(row.record) }}
            </span>
          </span>
          <span class="hist-source" :title="sourceText(row.record)">
            <Icon :name="sourceIcons[sourceOf(row.record)]" :size="14" />
            <span class="sr-only">{{ sourceText(row.record) }}</span>
          </span>
          <span
            v-if="showSender"
            class="hist-sender"
            :title="senderName(row.record)"
            :aria-label="`${t('history.sender')}: ${senderName(row.record)}`"
          >{{ senderName(row.record) }}</span>
          <span class="hist-when">{{ formatClock(row.record.startedAt) }}</span>
        </button>
      </template>

      <div v-if="!groups.length && !records.olderLoading" class="hist-empty">
        {{ records.records.length ? t('common.nothingFound') : t('history.empty') }}
      </div>

      <div v-if="records.olderLoading" class="hist-more">
        {{ t('history.loadingOlder') }}
      </div>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.history-page {
  @apply flex-1 min-h-0 flex flex-col;
  --clock-width: 2.875rem;
}

.history-page:lang(en) {
  --clock-width: 4rem;
}

.hist-bar {
  @apply flex flex-wrap items-center flex-none;
  min-height: 3.5rem;
  gap: 0.625rem;
  padding: 0.75rem 1.25rem;
}

.hist-search {
  @apply flex items-center;
  flex: 1 1 0;
  min-width: 8.75rem;
  max-width: 17.5rem;
  height: 1.875rem;
  gap: 0.4375rem;
  padding: 0 0.625rem;
  border-radius: 0.4375rem;
  box-shadow: inset 0 0 0 1px var(--border-strong);
  color: var(--text-tertiary);
}

.hist-search:focus-within {
  box-shadow: inset 0 0 0 1px var(--accent);
}

.hist-search-input {
  @apply flex-1 min-w-0;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--text);
  font: inherit;
}

.hist-seg {
  @apply flex-none;
}

.hist-quick-filters {
  @apply flex flex-none items-center;
  gap: 0.625rem;
}

.hist-quick-filters::before {
  content: '';
  width: 1px;
  height: 1rem;
  background: var(--border);
}

.hist-quick {
  @apply flex items-center whitespace-nowrap border-0 bg-transparent cursor-pointer;
  height: 1.75rem;
  padding: 0 0.6875rem;
  gap: 0.375rem;
  border-radius: 0.875rem;
  box-shadow: inset 0 0 0 1px var(--border);
  color: var(--text-secondary);
  font: inherit;
}

.hist-quick.muted:not([aria-pressed='true']) {
  opacity: 0.5;
}

.hist-quick:hover {
  color: var(--text);
  opacity: 1;
}

.hist-quick[aria-pressed='true'] {
  background: var(--bg-hover);
  box-shadow: none;
  color: var(--text);
}

.hist-quick-dot {
  @apply flex-none rounded-full;
  width: 0.4375rem;
  height: 0.4375rem;
}

.hist-quick-dot.error {
  background: var(--red);
}

.hist-quick-dot.slow {
  background: var(--orange);
}

.hist-quick-count {
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}

.hist-chip {
  @apply flex items-center min-w-0;
  flex: 0 1 auto;
  height: 1.75rem;
  max-width: 16.25rem;
  gap: 0.3125rem;
  padding: 0 0.3125rem 0 0.625rem;
  border-radius: 0.4375rem;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: var(--text-12);
}

.hist-chip-text {
  @apply truncate;
}

.hist-chip-x {
  @apply flex items-center justify-center flex-none;
  width: 1.125rem;
  height: 1.125rem;
  border: 0;
  border-radius: 0.3125rem;
  background: transparent;
  color: inherit;
  cursor: default;
}

.hist-chip-x:hover {
  background: var(--accent-soft);
}

.hist-actions {
  @apply flex items-center min-w-0;
  margin-inline-start: auto;
  gap: 0.625rem;
}

.hist-count {
  @apply flex-none whitespace-nowrap;
  color: var(--text-tertiary);
  font-size: var(--text-12);
  font-variant-numeric: tabular-nums;
}

.hist-clear {
  @apply flex items-center justify-center flex-none cursor-pointer;
  width: 2rem;
  height: 2rem;
  border: 0;
  border-radius: 0.5rem;
  background: transparent;
  color: var(--text-secondary);
  font: inherit;
}

.hist-clear:hover:not(:disabled) {
  background: var(--bg-hover);
  color: var(--text);
}

.hist-clear.open {
  background: var(--bg-active);
  color: var(--text);
}

.hist-clear:disabled {
  opacity: 0.35;
  cursor: default;
}

.hist-menu-head {
  @apply flex items-center flex-none text-text-tertiary;
  height: 1.625rem;
  padding: 0 0.5rem;
  font-size: var(--text-12);
}

.hist-menu-item {
  @apply flex items-center justify-between flex-none cursor-default;
  height: 1.75rem;
  gap: 0.625rem;
  padding: 0 0.5rem;
  border-radius: 0.4375rem;
  color: var(--text);
  font-size: var(--text-13);
}

.hist-menu-item:hover,
.hist-menu-item[data-highlighted] {
  background: var(--bg-hover);
  outline: none;
}

.hist-menu-item.danger {
  color: var(--red-text);
}

.hist-menu-item.danger:hover,
.hist-menu-item.danger[data-highlighted] {
  background: var(--red-soft);
}

.hist-menu-count {
  @apply flex-none;
  color: var(--text-tertiary);
  font-size: var(--text-12);
  font-variant-numeric: tabular-nums;
}

.hist-menu-sep {
  height: 1px;
  margin: 0.25rem 0.3125rem;
  background: var(--border);
}

.hist-rec {
  @apply flex items-center flex-none;
  margin: 0 1.25rem;
  height: 2.875rem;
  gap: 0.75rem;
  padding: 0 0.5rem 0 0.875rem;
  border-radius: 0.625rem;
  background: var(--raise);
  box-shadow: inset 0 0 0 1px var(--border);
}

.hist-rec-dot {
  @apply flex-none;
  width: 0.5rem;
  height: 0.5rem;
  border-radius: 999px;
  background: var(--red);
  box-shadow: 0 0 0 0.1875rem var(--red-soft);
}

.hist-rec.paused .hist-rec-dot {
  background: var(--text-tertiary);
  box-shadow: none;
}

.hist-rec-title {
  @apply flex-none font-semibold;
}

.hist-rec-line {
  @apply flex-1 min-w-0 fade-end text-text-secondary;
}

.hist-rec-btn {
  @apply flex-none;
  height: 2rem;
  padding: 0 0.75rem;
  border: 0;
  border-radius: 0.5rem;
  background: var(--bg-panel);
  color: var(--text);
  font: inherit;
  cursor: default;
  box-shadow: 0 0 0 1px var(--border);
}

.hist-rec-btn:hover {
  background: var(--bg-hover);
}

.hist-scroll {
  @apply flex-1 min-h-0 overflow-auto;
  container-type: inline-size;
  padding: 0 0.5rem 1.25rem;
}

.hist-row {
  @apply grid w-full items-center border-0 bg-transparent text-start cursor-pointer;
  grid-template-columns: 3.25rem minmax(0, 1fr) 3.5rem min(9.375rem, 25%) 1.625rem var(--clock-width);
  column-gap: 0.5rem;
  height: 2rem;
  padding: 0 0.75rem;
  border-radius: 0.5rem;
  color: var(--text);
  font: inherit;
}

.with-sender .hist-row {
  grid-template-columns: 3.25rem minmax(0, 1fr) 3.5rem min(9.375rem, 20%) 1.625rem minmax(5rem, 8.5rem) var(--clock-width);
}

.hist-sender {
  @apply truncate;
  color: var(--text-secondary);
  font-size: var(--text-12);
}

.hist-row:hover,
.hist-row:focus-visible {
  background: var(--bg-hover);
}

.hist-row.indented {
  padding-inline-start: 1.75rem;
}

.hist-group {
  @apply flex items-baseline;
  gap: 0.375rem;
  font-size: var(--text-12);
  color: var(--text-tertiary);
  padding: 0.875rem 0.75rem 0.375rem;
}

.hist-group > :first-child {
  color: var(--text-secondary);
  font-weight: 600;
}

.hist-method {
  @apply truncate;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 550;
}

.hist-addr {
  @apply flex items-baseline min-w-0;
  overflow: hidden;
  gap: 0.5rem;
}

.hist-url {
  @apply min-w-0 truncate;
  font-family: var(--mono);
  font-size: var(--text-13);
}

.hist-host {
  color: var(--text-tertiary);
}

.hist-operation {
  @apply flex-none truncate text-text-secondary;
  max-width: 55%;
}

.hist-repeat {
  @apply flex flex-none items-center;
  height: 1.125rem;
  padding: 0 0.3125rem 0 0.4375rem;
  gap: 0.1875rem;
  border-radius: 0.5625rem;
  background: var(--chip);
  color: var(--text-secondary);
  font-size: var(--text-11);
  font-weight: 600;
}

.hist-repeat .expanded {
  transform: rotate(90deg);
}

.hist-status {
  @apply flex justify-end min-w-0;
}

.hist-metrics,
.hist-when {
  @apply truncate text-right;
  color: var(--text-secondary);
  font-size: var(--text-12);
  font-variant-numeric: tabular-nums;
}

.hist-metrics .slow {
  color: var(--orange-text);
  font-weight: 600;
}

.hist-size,
.hist-when {
  color: var(--text-tertiary);
}

.hist-source {
  @apply flex justify-center;
  color: var(--text-tertiary);
}

@container (max-width: 31.25rem) {
  .hist-row {
    grid-template-columns: 2.75rem minmax(0, 1fr) 2.75rem min(8rem, 26%) var(--clock-width);
    column-gap: 0.375rem;
  }

  .hist-source {
    display: none;
  }

  .with-sender .hist-row {
    grid-template-columns: 2.75rem minmax(0, 1fr) 2.75rem 6rem var(--clock-width);
  }

  .with-sender .hist-metrics {
    display: none;
  }
}

.hist-empty {
  padding: 2.5rem 0.5rem;
  text-align: center;
  color: var(--text-tertiary);
}

.hist-more {
  @apply flex items-center justify-center text-text-tertiary;
  height: 3rem;
  font-size: var(--text-12);
}
</style>
