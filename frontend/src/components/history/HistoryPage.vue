<script setup lang="ts">
import { computed, onMounted, useTemplateRef, watch } from 'vue'
import { t } from '../../i18n'
import { originOf } from '../../lib/recordSource'
import { tabKeyOf } from '../../lib/recordTabs'
import { useRecordsStore } from '../../stores/records'
import { useLoadOlder } from '../../composables/useLoadOlder'
import { useRecordFilter } from '../../composables/useRecordFilter'
import { useRecordSenders } from '../../composables/useRecordSenders'
import NoMatches from '../ui/NoMatches.vue'
import HistoryCaptureBar from './HistoryCaptureBar.vue'
import HistoryRow from './HistoryRow.vue'
import HistoryToolbar from './HistoryToolbar.vue'

// Every request the workspace sent, newest first and grouped by day: the toolbar filters it, the
// capture bar is over it while a browser records, and older days load as the list nears its end.
const records = useRecordsStore()
const { shown: showSender, senderName } = useRecordSenders()
const { loadIfNearEnd } = useLoadOlder()
const scrollEl = useTemplateRef<HTMLElement>('scrollEl')

const { errorCount, slowCount, rows, groups, toggleRepeat, collapseRepeats } = useRecordFilter({
  records: () => records.records,
  query: () => records.historyQuery,
  errorsOnly: () => records.historyErrorsOnly,
  slowOnly: () => records.historySlowOnly,
  keep: (record) =>
    (records.historySource === 'all' || originOf(record) === records.historySource) &&
    (!records.sessionFilter || tabKeyOf(record) === records.sessionFilter),
})

const shownIds = computed(() => rows.value.map((record) => record.id))

// A plain click selects the preview; Cmd/Ctrl-click opens a separate tab.
function open(id: string, event: MouseEvent) {
  void records.selectRecord(id, event.metaKey || event.ctrlKey)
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
  <div class="history-page">
    <HistoryToolbar :shown="shownIds" :error-count="errorCount" :slow-count="slowCount" />
    <HistoryCaptureBar />

    <div ref="scrollEl" class="hist-scroll" @scroll.passive="onScroll">
      <template v-for="group in groups" :key="group.day">
        <div class="hist-group">
          <span>{{ group.label }}</span>
          <span>· {{ group.count }}</span>
        </div>

        <HistoryRow
          v-for="row in group.rows"
          :key="row.repeatCount ? `repeat:${row.record.id}` : row.record.id"
          :row
          :sender="showSender ? senderName(row.record) : null"
          @open="open(row.record.id, $event)"
          @toggle="toggleRepeat(row.record.id)"
        />
      </template>

      <NoMatches
        v-if="!groups.length && !records.olderLoading && records.historyQuery.trim()"
        v-model="records.historyQuery"
        class="hist-empty"
      />
      <div v-else-if="!groups.length && !records.olderLoading" class="hist-empty">
        {{ records.records.length ? t('common.noFilterMatches') : t('history.empty') }}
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

.hist-scroll {
  @apply flex-1 min-h-0 overflow-auto;
  container-type: inline-size;
  padding: 0 0.5rem 1.25rem;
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
