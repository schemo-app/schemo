<script setup lang="ts">
import { onMounted, useTemplateRef, watch } from 'vue'
import type { Record as RequestRecord } from '../../../bindings/schemo/internal/domain'
import { t } from '../../i18n'
import type { repeatedRecordsByDay } from '../../lib/requestRecord'
import { useRecordsStore } from '../../stores/records'
import { useLoadOlder } from '../../composables/useLoadOlder'
import NoMatches from '../ui/NoMatches.vue'
import RecordRow from './RecordRow.vue'

// A page's records grouped by day, newest first, reading older days as the list nears its end. The
// page filters them and names the source of each in the row's slot; this draws them, says why there
// are none, and goes back to the top when `filters` change.
const { groups, empty, filters, senderOf } = defineProps<{
  groups: ReturnType<typeof repeatedRecordsByDay>
  /** What the list says when there is nothing and no search to blame. */
  empty: string
  filters: unknown[]
  /** Who sent a record, in a team workspace; null leaves the column out. */
  senderOf?: ((record: RequestRecord) => string) | null
}>()
const query = defineModel<string>('query', { required: true })
defineEmits<{ toggle: [id: string] }>()

const records = useRecordsStore()
const { loadIfNearEnd } = useLoadOlder()
const scrollEl = useTemplateRef<HTMLElement>('scrollEl')

// A plain click selects the preview; Cmd/Ctrl-click opens a separate tab.
function open(id: string, event: MouseEvent) {
  void records.selectRecord(id, event.metaKey || event.ctrlKey)
}

const onScroll = () => loadIfNearEnd(scrollEl.value)

// Filters and collapsed runs can leave no scrollbar even when older records are available.
onMounted(onScroll)
watch(() => groups, onScroll, { flush: 'post' })
watch(() => filters, () => {
  if (scrollEl.value) scrollEl.value.scrollTop = 0
}, { deep: true })
</script>

<template>
  <div ref="scrollEl" class="record-list" @scroll.passive="onScroll">
    <template v-for="group in groups" :key="group.day">
      <div class="day">
        <span>{{ group.label }}</span>
        <span>· {{ group.count }}</span>
      </div>

      <RecordRow
        v-for="row in group.rows"
        :key="row.repeatCount ? `repeat:${row.record.id}` : row.record.id"
        :row
        :sender="senderOf ? senderOf(row.record) : null"
        @open="open(row.record.id, $event)"
        @toggle="$emit('toggle', row.record.id)"
      >
        <template #source><slot name="source" :record="row.record" /></template>
      </RecordRow>
    </template>

    <template v-if="!groups.length && !records.olderLoading">
      <NoMatches v-if="query.trim()" v-model="query" class="note" />
      <div v-else class="note">{{ empty }}</div>
    </template>

    <div v-if="records.olderLoading" class="more">{{ t('history.loadingOlder') }}</div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.record-list {
  @apply flex-1 min-h-0 overflow-auto;
  container-type: inline-size;
  padding: 0 0.5rem 1.25rem;
  --clock-width: 2.875rem;
}

.record-list:lang(en) {
  --clock-width: 4rem;
}

.day {
  @apply flex items-baseline;
  gap: 0.375rem;
  font-size: var(--text-12);
  color: var(--text-tertiary);
  padding: 0.875rem 0.75rem 0.375rem;
}

.day > :first-child {
  color: var(--text-secondary);
  font-weight: 600;
}

.note {
  padding: 2.5rem 0.5rem;
  text-align: center;
  color: var(--text-tertiary);
}

.more {
  @apply flex items-center justify-center text-text-tertiary;
  height: 3rem;
  font-size: var(--text-12);
}
</style>
