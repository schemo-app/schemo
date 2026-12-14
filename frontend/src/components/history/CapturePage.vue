<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue'
import { t } from '../../i18n'
import { tabKeyOf } from '../../lib/recordTabs'
import { useCaptureStore } from '../../stores/capture'
import { useRecordsStore } from '../../stores/records'
import { useCaptureStatus } from '../../composables/useCaptureStatus'
import { useLoadOlder } from '../../composables/useLoadOlder'
import { useRecordFilter } from '../../composables/useRecordFilter'
import NoMatches from '../ui/NoMatches.vue'
import CaptureHeader from './CaptureHeader.vue'
import CaptureIntro from './CaptureIntro.vue'
import CaptureRow from './CaptureRow.vue'
import CaptureRules from './CaptureRules.vue'

// What the browser extension caught, by tab: an introduction until a browser first connects, then
// the captured requests grouped by day, narrowed by the header's filters and tab.
const records = useRecordsStore()
const capture = useCaptureStore()
const { status } = useCaptureStatus()
const { loadIfNearEnd } = useLoadOlder()
const scrollEl = useTemplateRef<HTMLElement>('scrollEl')

const selected = ref('')
const query = ref('')
const errorsOnly = ref(false)
const slowOnly = ref(false)

const { errorCount, slowCount, rows, groups, toggleRepeat } = useRecordFilter({
  records: () => records.browserRecords,
  query: () => query.value,
  errorsOnly: () => errorsOnly.value,
  slowOnly: () => slowOnly.value,
  keep: (record) => !selected.value || tabKeyOf(record) === selected.value,
  scopeOf: tabKeyOf,
})
const filtering = computed(() => errorsOnly.value || slowOnly.value)

// A plain click selects the preview; Cmd/Ctrl-click opens a separate tab.
function open(id: string, event: MouseEvent) {
  void records.selectRecord(id, event.metaKey || event.ctrlKey)
}

const onScroll = () => loadIfNearEnd(scrollEl.value)

// Filters and collapsed runs can leave no scrollbar even when older records are available.
onMounted(onScroll)
watch(groups, onScroll, { flush: 'post' })
watch([selected, query, errorsOnly, slowOnly], () => {
  if (scrollEl.value) scrollEl.value.scrollTop = 0
})
</script>

<template>
  <div class="capture-page">
    <CaptureIntro v-if="!capture.connected && !capture.sessions.length" :status />

    <template v-else>
      <CaptureHeader
        v-model:selected="selected"
        v-model:query="query"
        v-model:errors-only="errorsOnly"
        v-model:slow-only="slowOnly"
        :error-count="errorCount"
        :slow-count="slowCount"
        :count="rows.length"
      />
      <div ref="scrollEl" class="cap-scroll" @scroll.passive="onScroll">
        <template v-for="group in groups" :key="group.day">
          <div class="cap-group">
            {{ group.label }} <span class="font-normal text-text-tertiary">· {{ group.count }}</span>
          </div>
          <CaptureRow
            v-for="row in group.rows"
            :key="row.repeatCount ? `repeat:${row.record.id}` : row.record.id"
            :row
            @open="open(row.record.id, $event)"
            @toggle="toggleRepeat(row.record.id)"
          />
        </template>
        <NoMatches v-if="!rows.length && query.trim()" v-model="query" class="cap-empty" />
        <div v-else-if="!rows.length" class="cap-empty">
          {{ filtering ? t('common.noFilterMatches') : selected ? t('capture.noTabRequests') : t('capture.noSessions') }}
        </div>
        <div v-if="records.olderLoading" class="cap-empty">{{ t('history.loadingOlder') }}</div>
      </div>
      <CaptureRules />
    </template>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.capture-page {
  @apply flex-1 min-w-0 min-h-0 flex flex-col;
  container-type: inline-size;
}

.cap-scroll {
  @apply flex-1 min-h-0 overflow-auto;
  padding: 0 0.5rem 0.75rem;
}

.cap-group {
  @apply text-12 font-semibold text-text-secondary;
  padding: 0.625rem 0.75rem 0.375rem;
}

.cap-empty {
  @apply text-text-tertiary text-center;
  padding: 2.5rem 0.5rem;
}
</style>
