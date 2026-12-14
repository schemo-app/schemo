<script setup lang="ts">
import { formatClock, t } from '../../i18n'
import { methodInkClass } from '../../lib/format'
import { tabKeyOf } from '../../lib/recordTabs'
import { durationLabel, isSlow, responseSize, type RecordRow } from '../../lib/requestRecord'
import Icon from '../ui/Icon.vue'
import StatusBadge from '../ui/StatusBadge.vue'
import TabFavicon from './TabFavicon.vue'

// One captured request, with the browser tab it came from; or the summary of a run of repeats,
// which opens into them.
const { row } = defineProps<{ row: RecordRow }>()

const emit = defineEmits<{
  open: [event: MouseEvent]
  toggle: []
}>()

function onClick(event: MouseEvent) {
  if (row.repeatCount) emit('toggle')
  else emit('open', event)
}
</script>

<template>
  <button
    type="button"
    class="cap-row"
    :class="{ indented: row.indented }"
    :aria-expanded="row.repeatCount ? row.expanded : undefined"
    @click="onClick"
  >
    <span class="cap-method" :class="methodInkClass(row.record.method)">{{ row.record.method }}</span>
    <span class="cap-address-cell">
      <span class="cap-address" :title="row.repeatCount ? undefined : row.record.url">
        <span class="text-text-tertiary">{{ row.host }}</span>{{ row.path === '/' ? '' : row.path }}
      </span>
      <span v-if="row.repeatCount" class="cap-repeat" :title="row.expanded ? t('history.collapseRepeated') : t('history.showRepeated', { n: row.repeatCount })">
        ×{{ row.repeatCount }}<Icon :name="row.expanded ? 'ChevronDown' : 'ChevronRight'" :size="9" :stroke-width="1.5" />
      </span>
    </span>
    <span class="text-end">
      <StatusBadge :status="row.record.status" :failed="!!row.record.error" />
    </span>
    <span class="cap-num text-end">
      <span v-if="!row.expanded" :class="isSlow(row.record) && !row.repeatCount ? 'cap-slow' : 'text-text-secondary'">{{ durationLabel(row.record) }}</span>
      <span v-if="!row.repeatCount && row.record.responseBody?.size" class="text-text-tertiary"> · {{ responseSize(row.record) }}</span>
    </span>
    <span class="cap-row-tab" :title="row.record.tabTitle || row.record.tabURL">
      <TabFavicon
        class="small"
        :src="row.record.favIconUrl"
        :label="row.record.tabTitle || row.record.tabURL || t('history.tab')"
        :tab-key="tabKeyOf(row.record)"
      />
    </span>
    <span class="cap-num text-end text-text-tertiary">{{ formatClock(row.record.startedAt) }}</span>
  </button>
</template>

<style scoped>
@reference "../../style.css";

.cap-row {
  @apply grid items-center min-w-0 w-full rounded-lg border-0 bg-transparent text-text text-start cursor-pointer;
  grid-template-columns: 3.25rem minmax(0, 1fr) 3.5rem minmax(4.25rem, 9.375rem) 1.625rem var(--clock-width);
  column-gap: 0.5rem;
  height: 2rem;
  padding: 0 0.75rem;
  --clock-width: 2.875rem;
}

.cap-row:lang(en) {
  --clock-width: 4rem;
}

.cap-row.indented {
  padding-inline-start: 1.625rem;
}

@container (max-width: 30rem) {
  .cap-row {
    grid-template-columns: 2.625rem minmax(0, 1fr) 3.125rem 3.75rem 1.125rem var(--clock-width);
    column-gap: 0.3125rem;
    padding-inline: 0.5rem;
  }

  .cap-row.indented {
    padding-inline-start: 1.125rem;
  }
}

.cap-address-cell {
  @apply flex items-center min-w-0 gap-2;
}

.cap-repeat {
  @apply inline-flex items-center shrink-0 rounded-full px-2 text-11 font-semibold text-text-secondary;
  gap: 0.1875rem;
  background: var(--chip);
}

.cap-slow {
  color: var(--orange-text);
  font-weight: 600;
}

.cap-row:hover {
  background: var(--bg-hover);
}

.cap-row:focus-visible {
  outline-offset: -2px;
}

.cap-row-tab {
  @apply flex justify-center;
}

.cap-method {
  @apply font-mono text-11;
  font-weight: 550;
}

.cap-address {
  @apply min-w-0 truncate font-mono text-13;
}

.cap-num {
  @apply tabular-nums text-12;
}
</style>
