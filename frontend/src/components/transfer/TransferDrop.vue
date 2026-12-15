<script setup lang="ts">
import FileDrop from '../ui/FileDrop.vue'
import { t } from '../../i18n'

// Where a file comes in: dropped on it, or chosen through the dialog a click opens.
defineProps<{ hint: string; disabled?: boolean }>()
const emit = defineEmits<{ files: [paths: string[]]; pick: [] }>()
</script>

<template>
  <FileDrop as="button" type="button" class="drop" :disabled @files="emit('files', $event)" @click="emit('pick')">
    <span>{{ t('transfer.drop') }} <span class="pick">{{ t('transfer.choose') }}</span></span>
    <span class="hint">{{ hint }}</span>
  </FileDrop>
</template>

<style scoped>
@reference "../../style.css";

.drop {
  @apply flex flex-col flex-none items-center justify-center text-center;
  height: 8.75rem;
  gap: 0.25rem;
  border-radius: 0.625rem;
  border: 1px dashed var(--border);
  background: var(--bg-panel);
  cursor: default;
}

.pick {
  color: var(--accent);
}

.hint {
  color: var(--text-tertiary);
  font-size: var(--text-12);
}
</style>
