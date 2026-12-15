<script setup lang="ts">
import { computed } from 'vue'
import TokenInput from './TokenInput.vue'
import { isNumberText } from '../../lib/format'

// A value in a table of rows: tinted as a string or a number, its {{variables}} marked.
const { value, variant = 'plain' } = defineProps<{
  value: string
  placeholder?: string
  variant?: 'plain' | 'cell'
}>()

const emit = defineEmits<{ (e: 'change', value: string): void }>()

const valueClass = computed(() => (isNumberText(value) ? 'num' : 'str'))
</script>

<template>
  <TokenInput
    class="row-cell"
    :class="variant"
    :value
    :placeholder
    :text-class="valueClass"
    @input="emit('change', $event)"
  />
</template>

<style scoped>
@reference "../../style.css";

.row-cell :deep(.token-text) {
  @apply min-w-0 bg-transparent border-0 outline-none text-13 p-0 rounded-sm;
  font-family: var(--mono);
  color: var(--text);
}

.row-cell :deep(.token-text.str) {
  color: var(--tok-str);
}

.row-cell :deep(.token-text.num) {
  color: var(--tok-num);
}

.row-cell :deep(.token-field:focus) {
  background: var(--bg-inset);
}

.row-cell :deep(.token-field.veiled) {
  color: transparent;
}

.row-cell.cell {
  @apply flex-1 w-full;
}

.cell :deep(.token-text) {
  @apply w-full;
  height: 1.625rem;
  padding: 0 0.5rem;
  border-radius: 0.375rem;
  font-size: var(--text-13);
}

.cell :deep(.token-field:hover) {
  background: var(--bg-hover);
}

.cell :deep(.token-field:focus) {
  background: var(--bg-inset);
  box-shadow: 0 0 0 1px var(--accent);
}

.cell :deep(.token-text.str:not(.veiled)) {
  color: var(--text);
}

.cell :deep(.token-field::placeholder) {
  color: var(--text-tertiary);
}
</style>
