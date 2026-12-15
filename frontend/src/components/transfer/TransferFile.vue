<script setup lang="ts">
import Icon, { type IconName } from '../ui/Icon.vue'
import { t } from '../../i18n'

// The file or address a transfer is about to read: its name, a line under it, and the way to pick
// another when the caller listens for `replace`. While it is being read, a shimmer of the same size.
const { icon = 'FileText', loading = false } = defineProps<{
  name?: string
  meta?: string
  icon?: IconName
  loading?: boolean
  replaceable?: boolean
}>()
const emit = defineEmits<{ replace: [] }>()
</script>

<template>
  <div v-if="loading" class="file" :title="t('transfer.loadingFile')">
    <span class="sk sk-icon"></span>
    <div class="sk-lines">
      <span class="sk sk-name"></span>
      <span class="sk sk-meta"></span>
    </div>
  </div>
  <div v-else class="file" :class="{ replaceable }">
    <Icon :name="icon" :size="16" class="icon" />
    <div class="text">
      <span class="name">{{ name }}</span>
      <span class="meta" :title="meta">{{ meta }}</span>
    </div>
    <button v-if="replaceable" type="button" class="replace" @click="emit('replace')">
      {{ t('transfer.replace') }}
    </button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.file {
  @apply flex flex-none items-center;
  gap: 0.6875rem;
  padding: 0.625rem 0.75rem;
  border-radius: 0.625rem;
  box-shadow: inset 0 0 0 1px var(--border);
}

.file.replaceable {
  padding-inline-end: 0.3125rem;
}

.icon {
  @apply flex-none;
  color: var(--text-secondary);
}

.text {
  @apply flex flex-col flex-1 min-w-0;
  gap: 0.0625rem;
}

.name {
  @apply font-medium truncate;
}

.meta {
  @apply truncate;
  color: var(--text-tertiary);
  font-size: var(--text-12);
}

.replace {
  @apply flex-none border-0 cursor-pointer;
  height: 1.75rem;
  padding: 0 0.5rem;
  border-radius: 0.4375rem;
  background: transparent;
  color: var(--accent);
  font: inherit;
}

.replace:hover {
  background: var(--bg-hover);
}

.sk-icon {
  width: 1rem;
  height: 1rem;
  border-radius: 0.25rem;
}

.sk-lines {
  @apply flex flex-col flex-1 min-w-0;
  gap: 0.375rem;
}

.sk-name {
  width: 42%;
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.sk-meta {
  width: 28%;
  height: 0.5rem;
  border-radius: 0.25rem;
}
</style>
