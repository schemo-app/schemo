<script setup lang="ts">
import { t } from '../../i18n'
import SearchField from '../ui/SearchField.vue'

// The search and the two quick filters over a list of records. What a page adds between them, such
// as the source switch, goes in the slot. The counts are of what the search leaves.
const { errorCount, slowCount } = defineProps<{ errorCount: number; slowCount: number }>()
const query = defineModel<string>('query', { required: true })
const errorsOnly = defineModel<boolean>('errorsOnly', { required: true })
const slowOnly = defineModel<boolean>('slowOnly', { required: true })
</script>

<template>
  <div class="record-filters">
    <SearchField v-model="query" class="search" :label="t('history.filterPlaceholder')" />
    <slot />
    <div class="quick" :class="{ divided: $slots.default }">
      <button
        type="button"
        :class="{ muted: !errorCount }"
        :aria-pressed="errorsOnly"
        :title="t('history.errorsHint')"
        @click="errorsOnly = !errorsOnly"
      >
        <span class="dot error"></span>
        {{ t('history.errors') }}
        <span class="count">{{ errorCount }}</span>
      </button>
      <button
        type="button"
        :class="{ muted: !slowCount }"
        :aria-pressed="slowOnly"
        :title="t('history.slowHint')"
        @click="slowOnly = !slowOnly"
      >
        <span class="dot slow"></span>
        {{ t('history.slow') }}
        <span class="count">{{ slowCount }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.record-filters {
  @apply flex flex-1 flex-wrap items-center min-w-0;
  gap: 0.625rem;
}

.search {
  flex: 1 1 0;
  min-width: 8.75rem;
  max-width: 17.5rem;
}

.quick {
  @apply flex flex-none items-center;
  gap: 0.625rem;
}

.quick.divided::before {
  content: '';
  width: 1px;
  height: 1rem;
  background: var(--border);
}

.quick button {
  @apply flex items-center whitespace-nowrap border-0 bg-transparent cursor-pointer;
  height: 1.75rem;
  padding: 0 0.6875rem;
  gap: 0.375rem;
  border-radius: 0.875rem;
  box-shadow: inset 0 0 0 1px var(--border);
  color: var(--text-secondary);
  font: inherit;
}

.quick button.muted:not([aria-pressed='true']) {
  opacity: 0.5;
}

.quick button:hover {
  color: var(--text);
  opacity: 1;
}

.quick button[aria-pressed='true'] {
  background: var(--bg-hover);
  box-shadow: none;
  color: var(--text);
}

.dot {
  @apply flex-none rounded-full;
  width: 0.4375rem;
  height: 0.4375rem;
}

.dot.error {
  background: var(--red);
}

.dot.slow {
  background: var(--warn-dot);
}

.count {
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}
</style>
