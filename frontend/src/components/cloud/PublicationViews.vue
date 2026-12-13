<script setup lang="ts">
import { computed } from 'vue'
import type { ActivityPeriod, PublicationActivity } from '../../../bindings/schemo/internal/domain'
import { PERIODS, barsOf } from '../../lib/publicationStats'
import { formatNumber, t, type MessageKey } from '../../i18n'

// How often a page was read over a period, and what readers did there.
const { activity, period } = defineProps<{ activity: PublicationActivity | null; period: ActivityPeriod }>()
const emit = defineEmits<{ period: [value: ActivityPeriod] }>()

const bars = computed(() => barsOf(activity?.series, period))

const counted = (n: number, word: MessageKey) => ({ n: formatNumber(n), label: t(word, n) })
const readers = computed(() => counted(activity?.readers ?? 0, 'publications.factReaders'))
const facts = computed(() => [
  counted(activity?.tries ?? 0, 'publications.factTries'),
  counted(activity?.imports ?? 0, 'publications.factImports'),
])
</script>

<template>
  <div class="head">
    <h3 class="title">{{ t('publications.viewsTitle') }}</h3>
    <button v-for="choice in PERIODS" :key="choice.value" type="button" class="pick" :aria-pressed="choice.value === period"
      @click="emit('period', choice.value)">
      {{ t(choice.label) }}
    </button>
  </div>
  <div class="total">
    <span class="total-n">{{ formatNumber(activity?.views ?? 0) }}</span>
    <span class="quiet">{{ readers.n }} {{ readers.label }}</span>
  </div>
  <div class="bars">
    <span v-for="(bar, at) in bars" :key="at" class="bar" :class="{ current: bar.current }" :style="{ height: bar.height }"
      :title="bar.title"></span>
  </div>
  <div class="facts">
    <span v-for="fact in facts" :key="fact.label"><span class="fact-n">{{ fact.n }}</span> {{ fact.label }}</span>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.head {
  @apply flex items-center text-12;
  padding: 1.5rem 0 0.25rem;
  gap: 0.625rem;
}

.title {
  @apply m-0 flex-1 text-12 font-semibold text-text-tertiary;
}

.pick {
  @apply flex flex-none items-center border-0 bg-transparent p-0 text-text-tertiary whitespace-nowrap cursor-default;
  height: 1.5rem;
  font: inherit;
}

.pick:hover {
  @apply text-text;
}

.pick[aria-pressed='true'] {
  @apply font-medium text-text;
}

.total {
  @apply flex items-baseline;
  gap: 0.5rem;
  padding-bottom: 0.75rem;
}

.total-n {
  @apply text-20 font-semibold;
  letter-spacing: -0.01em;
  font-variant-numeric: tabular-nums;
}

.quiet {
  @apply text-12 text-text-tertiary;
}

.bars {
  @apply flex items-end;
  height: 2.25rem;
  gap: 2px;
}

.bar {
  @apply flex-1 min-w-0;
  border-radius: 1.5px;
  background: color-mix(in srgb, var(--text-tertiary) 38%, transparent);
}

.bar.current {
  background: var(--accent);
}

.facts {
  @apply flex flex-wrap justify-between text-12 text-text-tertiary;
  gap: 0.25rem 0.5rem;
  padding-top: 0.625rem;
}

.fact-n {
  @apply text-text-secondary;
  font-variant-numeric: tabular-nums;
}
</style>
