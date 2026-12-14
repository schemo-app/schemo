<script setup lang="ts">
import { computed, ref } from 'vue'
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger } from 'reka-ui'
import { History } from '../../../bindings/schemo/internal/request'
import { daysAgo, t } from '../../i18n'
import { callOrToast } from '../../lib/calls'
import { ORIGIN_LABELS, type OriginFilter } from '../../lib/recordSource'
import { useRecordsStore } from '../../stores/records'
import { useHistorySession } from '../../composables/useHistorySession'
import { useToast } from '../../composables/useToast'
import Icon from '../ui/Icon.vue'
import Segment from '../ui/Segment.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'

// The history's filters and its clearing. The filters live in the records store, so the list and
// the sidebar read the same ones; `shown` is the ids the filters leave on screen.
const { shown, errorCount, slowCount } = defineProps<{
  shown: string[]
  errorCount: number
  slowCount: number
}>()

const records = useRecordsStore()
const { group: sessionGroup, title: sessionTitle } = useHistorySession()
const toast = useToast()

const clearOpen = ref(false)

const sources = computed(() =>
  (Object.keys(ORIGIN_LABELS) as OriginFilter[]).map((value) => ({ value, label: t(ORIGIN_LABELS[value]) })),
)

const count = computed(() =>
  shown.length === records.records.length
    ? t('history.requestsN', { n: shown.length })
    : t('history.countOf', { shown: shown.length, total: records.records.length }),
)

const hidden = computed(() => records.records.length - shown.length)
const older = computed(() => records.records.filter((record) => daysAgo(record.startedAt) > 0))

// The store tells the person when the rows could not be deleted, so only a deletion that happened
// is announced here.
async function clearRecords(ids: string[], message: 'clearedShown' | 'clearedOlder') {
  if (!ids.length) return
  if (await records.clearRecords(ids)) toast.show(t(`history.${message}`, { n: ids.length }))
}

const clearShown = () => clearRecords(shown, 'clearedShown')
const clearOlder = () => clearRecords(older.value.map((record) => record.id), 'clearedOlder')

async function clearAll() {
  const removed = await callOrToast(History.ClearAll(), 'history.clearFailed')
  if (removed !== undefined) toast.show(t('history.clearedAll', { n: removed }))
}
</script>

<template>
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
        @pick="records.historySource = $event as OriginFilter"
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

        <DropdownMenuContent class="hist-menu" align="end" :side-offset="6">
          <div class="hist-menu-head">{{ t('history.clearHead') }}</div>

          <DropdownMenuItem
              v-if="shown.length && hidden"
              class="hist-menu-item"
              @select="clearShown"
          >
            <span>{{ t('history.clearShown') }}</span>
            <span class="hist-menu-count">{{ shown.length }}</span>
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
              v-if="(shown.length && hidden) || older.length"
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
</template>

<style scoped>
@reference "../../style.css";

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
  background: var(--warn-dot);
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
  color: var(--accent-ink);
  font-size: var(--text-12);
}

.hist-chip-text {
  @apply truncate;
}

.hist-chip-x {
  @apply hit-area flex items-center justify-center flex-none;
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
</style>
