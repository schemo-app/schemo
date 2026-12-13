<script setup lang="ts">
import type { Record as RequestRecord } from '../../../bindings/schemo/internal/domain'
import { formatClock, t } from '../../i18n'
import { methodInkClass } from '../../lib/format'
import { protocolOf, requestLabel } from '../../lib/protocol'
import { ORIGIN_ICONS, originOf, originText } from '../../lib/recordSource'
import { durationLabel, isSlow, recordSize, type RecordRow } from '../../lib/requestRecord'
import Icon from '../ui/Icon.vue'
import StatusBadge from '../ui/StatusBadge.vue'

// One line of the history: a record, or the summary of a run of repeats that opens into them.
// `sender` is set in a team workspace, where the line names who sent the request.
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
  return !!record.error && !(protocolOf(record.protocol).status && record.statusText)
}

function onClick(event: MouseEvent) {
  if (row.repeatCount) emit('toggle')
  else emit('open', event)
}
</script>

<template>
  <button
    type="button"
    class="hist-row"
    :class="{ indented: row.indented, 'with-sender': sender !== null }"
    :aria-expanded="row.repeatCount ? row.expanded : undefined"
    @click="onClick"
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
    <span class="hist-source" :title="originText(row.record)">
      <Icon :name="ORIGIN_ICONS[originOf(row.record)]" :size="14" />
      <span class="sr-only">{{ originText(row.record) }}</span>
    </span>
    <span
      v-if="sender !== null"
      class="hist-sender"
      :title="sender"
      :aria-label="`${t('history.sender')}: ${sender}`"
    >{{ sender }}</span>
    <span class="hist-when">{{ formatClock(row.record.startedAt) }}</span>
  </button>
</template>

<style scoped>
@reference "../../style.css";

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

.hist-row.with-sender {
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

.hist-row:focus-visible {
  outline-offset: -2px;
}

.hist-row.indented {
  padding-inline-start: 1.75rem;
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
  @apply truncate text-end;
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

  .hist-row.with-sender {
    grid-template-columns: 2.75rem minmax(0, 1fr) 2.75rem 6rem var(--clock-width);
  }

  .hist-row.with-sender .hist-metrics {
    display: none;
  }
}
</style>
