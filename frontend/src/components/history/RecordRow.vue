<script setup lang="ts">
import type { Record as RequestRecord } from '../../../bindings/schemo/internal/domain'
import { formatClock, t } from '../../i18n'
import { methodInkClass } from '../../lib/format'
import { protocolOf, requestLabel } from '../../lib/protocol'
import { durationLabel, isSlow, recordFailure, recordSize, type RecordRow } from '../../lib/requestRecord'
import Icon from '../ui/Icon.vue'
import StatusBadge from '../ui/StatusBadge.vue'

// One line of a list of records: a record, or the summary of a run of repeats that opens into them.
// The page draws where the record came from in the source slot. `sender` is set in a team
// workspace, where the line names who sent the request.
const { row, sender = null } = defineProps<{
  row: RecordRow
  sender?: string | null
}>()

const emit = defineEmits<{
  open: [event: MouseEvent]
  toggle: []
}>()

// A status line that already says what went wrong leaves the badge to it; a failure with no
// status is drawn as one.
function failedWithoutStatus(record: RequestRecord): boolean {
  return !!(record.error || record.failure) && !(protocolOf(record.protocol).status && record.statusText)
}

function onClick(event: MouseEvent) {
  if (row.repeatCount) emit('toggle')
  else emit('open', event)
}
</script>

<template>
  <button
    type="button"
    class="record-row"
    :class="{ indented: row.indented, 'with-sender': sender !== null }"
    :aria-expanded="row.repeatCount ? row.expanded : undefined"
    @click="onClick"
  >
    <span class="method" :class="methodInkClass(requestLabel(row.record))">
      {{ requestLabel(row.record) }}
    </span>

    <span class="address">
      <span class="url" :title="row.repeatCount ? undefined : row.record.url">
        <span class="host">{{ row.host }}</span>{{ row.path === '/' ? '' : row.path }}
      </span>
      <span v-if="row.record.operation" class="operation" :title="row.record.operation">
        {{ row.record.operation }}
      </span>
      <span
        v-if="row.repeatCount"
        class="repeat"
        :title="row.expanded ? t('history.collapseRepeated') : t('history.showRepeated', { n: row.repeatCount })"
      >
        ×{{ row.repeatCount }}
        <Icon name="ChevronRight" :size="9" :stroke-width="3" :class="{ expanded: row.expanded }" />
      </span>
    </span>

    <span class="status">
      <StatusBadge
        :status="row.record.status" :protocol="row.record.protocol" :failed="failedWithoutStatus(row.record)"
        :status-text="row.record.statusText" :title="recordFailure(row.record)?.text ?? row.record.statusText"
      />
    </span>

    <span class="metrics">
      <span v-if="!row.expanded" :class="{ slow: !row.repeatCount && isSlow(row.record) }">
        {{ durationLabel(row.record) }}
      </span>
      <span v-if="!row.repeatCount && !row.record.active && recordSize(row.record)" class="size">
        · {{ recordSize(row.record) }}
      </span>
    </span>
    <span class="source"><slot name="source" /></span>
    <span
      v-if="sender !== null"
      class="sender"
      :title="sender"
      :aria-label="`${t('history.sender')}: ${sender}`"
    >{{ sender }}</span>
    <span class="when">{{ formatClock(row.record.startedAt) }}</span>
  </button>
</template>

<style scoped>
@reference "../../style.css";

.record-row {
  @apply grid w-full items-center border-0 bg-transparent text-start cursor-pointer;
  grid-template-columns: 3.25rem minmax(0, 1fr) 3.5rem min(9.375rem, 25%) 1.625rem var(--clock-width);
  column-gap: 0.5rem;
  height: 2rem;
  padding: 0 0.75rem;
  border-radius: 0.5rem;
  color: var(--text);
  font: inherit;
}

.record-row.with-sender {
  grid-template-columns: 3.25rem minmax(0, 1fr) 3.5rem min(9.375rem, 20%) 1.625rem minmax(5rem, 8.5rem) var(--clock-width);
}

.sender {
  @apply truncate;
  color: var(--text-secondary);
  font-size: var(--text-12);
}

.record-row:hover,
.record-row:focus-visible {
  background: var(--bg-hover);
}

.record-row:focus-visible {
  outline-offset: -2px;
}

.record-row.indented {
  padding-inline-start: 1.75rem;
}

.method {
  @apply truncate;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 550;
}

.address {
  @apply flex items-baseline min-w-0;
  overflow: hidden;
  gap: 0.5rem;
}

.url {
  @apply min-w-0 truncate;
  font-family: var(--mono);
  font-size: var(--text-13);
}

.host {
  color: var(--text-tertiary);
}

.operation {
  @apply flex-none truncate text-text-secondary;
  max-width: 55%;
}

.repeat {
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

.repeat .expanded {
  transform: rotate(90deg);
}

.status {
  @apply flex justify-end min-w-0;
}

.metrics,
.when {
  @apply truncate text-end;
  color: var(--text-secondary);
  font-size: var(--text-12);
  font-variant-numeric: tabular-nums;
}

.metrics .slow {
  color: var(--orange-text);
  font-weight: 600;
}

.size,
.when {
  color: var(--text-tertiary);
}

.source {
  @apply flex justify-center;
  color: var(--text-tertiary);
}

@container (max-width: 31.25rem) {
  .record-row {
    grid-template-columns: 2.75rem minmax(0, 1fr) 2.75rem min(8rem, 26%) 1.125rem var(--clock-width);
    column-gap: 0.375rem;
  }

  .record-row.with-sender {
    grid-template-columns: 2.75rem minmax(0, 1fr) 2.75rem 1.125rem 6rem var(--clock-width);
  }

  .record-row.with-sender .metrics {
    display: none;
  }
}
</style>
