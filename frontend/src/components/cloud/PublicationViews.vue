<script setup lang="ts">
import { computed } from 'vue'
import Segment from '../ui/Segment.vue'
import type { ActivityPeriod, PublicationActivity } from '../../../bindings/schemo/internal/domain'
import { PERIODS, axisOf, barsOf, deltaOf, periodWords } from '../../lib/publicationStats'
import { formatNumber, t, type MessageKey } from '../../i18n'

// How often a page was read over a period, against the period before, and what readers did there.
const props = defineProps<{ activity: PublicationActivity | null; period: ActivityPeriod }>()
const emit = defineEmits<{ period: [value: ActivityPeriod] }>()

const choices = computed(() => PERIODS.map(value => ({ value, label: t(periodWords(value).pick) })))
const words = computed(() => periodWords(props.period))
const bars = computed(() => barsOf(props.activity?.series, props.period))
const delta = computed(() => deltaOf(props.activity?.views ?? 0, props.activity?.previousViews))
const axis = computed(() => axisOf(props.period))
const facts = computed(() => {
  const held = props.activity
  const counted: [number, MessageKey][] = [
    [held?.imports ?? 0, 'publications.factImports'],
    [held?.tries ?? 0, 'publications.factTries'],
    [held?.readers ?? 0, 'publications.factReaders'],
  ]
  return counted.map(([n, key]) => ({ n: formatNumber(n), label: t(key, n) }))
})
</script>

<template>
  <div class="views">
    <div class="head">
      <span class="head-title">{{ t('publications.viewsTitle') }}</span>
      <span>· {{ t(words.label) }}</span>
      <span class="head-gap"></span>
      <Segment size="xs" variant="toolbar" :grow="false" :options="choices" :value="props.period"
        @pick="emit('period', $event as ActivityPeriod)" />
    </div>
    <div class="total">
      <span class="total-n">{{ formatNumber(props.activity?.views ?? 0) }}</span>
      <template v-if="delta">
        <span class="delta" :class="delta.tone">{{ delta.text }}</span>
        <span class="delta-note">{{ t(words.versus) }}</span>
      </template>
    </div>
    <div class="bars">
      <span v-for="(bar, at) in bars" :key="at" class="bar" :class="{ current: bar.current }"
        :style="{ height: bar.height }" :title="bar.title"></span>
    </div>
    <div class="axis">
      <span>{{ axis[0] }}</span><span>{{ axis[1] }}</span><span>{{ axis[2] }}</span>
    </div>
    <div class="facts">
      <span v-for="fact in facts" :key="fact.label"><span class="fact-n">{{ fact.n }}</span> {{ fact.label }}</span>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.views {
  @apply flex flex-col min-w-0;
  gap: 0.625rem;
}

.head {
  @apply flex items-center text-text-tertiary;
  height: 1.75rem;
  gap: 0.375rem;
  font-size: var(--text-12);
}

.head-title {
  @apply text-text-secondary;
  font-weight: 600;
}

.head-gap {
  @apply flex-1;
}

.total {
  @apply flex items-baseline;
  gap: 0.625rem;
}

.total-n {
  font-size: 1.625rem;
  font-weight: 650;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
}

.delta {
  @apply text-text-tertiary;
  font-size: var(--text-12);
  font-weight: 600;
}

.delta.up {
  @apply text-green;
}

.delta.down {
  @apply text-red;
}

.delta-note {
  @apply text-text-tertiary;
  font-size: var(--text-12);
}

.bars {
  @apply flex items-end;
  height: 6rem;
  gap: 3px;
}

.bar {
  @apply flex-1 min-w-0;
  border-radius: 2px;
  background: color-mix(in srgb, var(--accent) 32%, transparent);
}

.bar.current {
  background: var(--accent);
}

.axis {
  @apply flex justify-between text-text-tertiary;
  font-size: var(--text-11);
  font-variant-numeric: tabular-nums;
}

.facts {
  @apply flex flex-wrap text-text-tertiary;
  gap: 0.375rem 1.375rem;
  padding-top: 0.25rem;
  font-size: var(--text-12);
}

.fact-n {
  @apply text-text;
  font-size: var(--text-13);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
</style>
