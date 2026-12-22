<script setup lang="ts">
import { computed, ref } from 'vue'
import { DropdownMenuRoot as DropdownMenu, DropdownMenuTrigger } from 'reka-ui'
import { History } from '../../../bindings/schemo/internal/request'
import { daysAgo, t } from '../../i18n'
import { callOrToast } from '../../lib/calls'
import { ORIGIN_LABELS, type OriginFilter } from '../../lib/recordSource'
import { useRecordsStore } from '../../stores/records'
import { useHistoryReach } from '../../composables/useHistoryReach'
import { useHistorySession } from '../../composables/useHistorySession'
import { useToast } from '../../composables/useToast'
import Confirm from '../ui/Confirm.vue'
import Icon from '../ui/Icon.vue'
import Segment from '../ui/Segment.vue'
import DropdownMenuContent from '../ui/DropdownMenuContent.vue'
import DropdownMenuItem from '../ui/DropdownMenuItem.vue'
import DropdownMenuSeparator from '../ui/DropdownMenuSeparator.vue'
import RecordFilters from './RecordFilters.vue'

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
type Clearing = 'shown' | 'older' | 'all'

// The whole history goes only after a question, as it does from the settings. A part of it asks too
// when others lose it as well.
const asking = ref<Clearing | null>(null)
const { reach } = useHistoryReach()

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

const questions = computed<Record<Clearing, { title: string; description: string; run: () => Promise<void> }>>(() => ({
  shown: { title: t('history.clearTitle'), description: `${t('history.clearShown')} · ${shown.length}`, run: clearShown },
  older: { title: t('history.clearTitle'), description: `${t('history.clearOlder')} · ${older.value.length}`, run: clearOlder },
  all: { title: t('settings.clearHistory'), description: t('settings.clearHistorySub'), run: clearAll },
}))
const question = computed(() => asking.value && questions.value[asking.value])

function clear(what: Clearing) {
  if (what === 'all' || reach.value) asking.value = what
  else void questions.value[what].run()
}

function confirmed() {
  const run = question.value?.run
  asking.value = null
  void run?.()
}

async function clearAll() {
  const removed = await callOrToast(History.ClearAll(), 'history.clearFailed')
  if (removed !== undefined) toast.show(t('history.clearedAll', { n: removed }))
}
</script>

<template>
  <div class="hist-bar">
    <RecordFilters
      v-model:query="records.historyQuery"
      v-model:errors-only="records.historyErrorsOnly"
      v-model:slow-only="records.historySlowOnly"
      :error-count
      :slow-count
    >
      <Segment
        class="flex-none"
        size="md"
        variant="toolbar"
        :grow="false"
        :options="sources"
        :value="records.historySource"
        @pick="records.historySource = $event as OriginFilter"
      />
    </RecordFilters>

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
          <div class="menu-head">{{ t('history.clearHead') }}</div>

          <DropdownMenuItem v-if="shown.length && hidden" @select="clear('shown')">
            <span class="menu-label-text">{{ t('history.clearShown') }}</span>
            <span class="menu-key">{{ shown.length }}</span>
          </DropdownMenuItem>

          <DropdownMenuItem v-if="older.length" @select="clear('older')">
            <span class="menu-label-text">{{ t('history.clearOlder') }}</span>
            <span class="menu-key">{{ older.length }}</span>
          </DropdownMenuItem>

          <DropdownMenuSeparator v-if="(shown.length && hidden) || older.length" />

          <DropdownMenuItem class="danger" @select="clear('all')">
            <span class="menu-label-text">{{ t('history.clearAll') }}</span>
            <span class="menu-key">{{ records.records.length }}</span>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Confirm
        v-if="question"
        :title="question.title"
        :description="question.description"
        :action="t('common.delete')"
        @close="asking = null"
        @confirm="confirmed"
      >
        <p v-if="reach" class="reach">{{ reach }}</p>
      </Confirm>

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

.reach {
  @apply m-0 text-13 font-semibold;
  color: var(--red-text);
  line-height: 1.5;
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

</style>
