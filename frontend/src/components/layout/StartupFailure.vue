<script setup lang="ts">
import type { StartupStatus } from '../../../bindings/schemo/internal/desktop'
import { System } from '../../../bindings/schemo/internal/app'
import { t } from '../../i18n'
import Button from '../ui/Button.vue'

// What the window shows instead of itself when the backend did not come up.
defineProps<{
  status: StartupStatus
  title: string
  // A data folder the system refused: there is nothing to open, and no path worth showing.
  folderRefused: boolean
  retrying: boolean
}>()

defineEmits<{ retry: [] }>()
</script>

<template>
  <div class="startup-failure">
    <div class="startup-title">{{ title }}</div>
    <p v-if="!folderRefused" class="startup-hint">{{ t('startup.hint') }}</p>
    <pre v-if="status.failure?.detail" class="startup-detail">{{ status.failure.detail }}</pre>
    <div class="startup-actions">
      <Button variant="primary" :disabled="retrying" @click="$emit('retry')">
        {{ retrying ? t('startup.retrying') : t('startup.retry') }}
      </Button>
      <Button v-if="!folderRefused" variant="outline" @click="System.OpenDataFolder()">
        {{ t('startup.openDataFolder') }}
      </Button>
    </div>
    <div v-if="!folderRefused" class="startup-path">{{ status.dbPath }}</div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.startup-failure {
  @apply flex-1 flex flex-col items-center justify-center gap-3 px-8 min-h-0 bg-bg;
}

.startup-title {
  @apply text-14 font-semibold text-text;
}

.startup-hint {
  @apply text-13 text-text-secondary text-center max-w-105;
}

.startup-detail {
  @apply max-w-130 max-h-40 overflow-auto text-12 text-text-tertiary;
  font-family: var(--mono);
  background: var(--bg-sidebar);
  border: 1px solid var(--border);
  border-radius: 0.5rem;
  padding: 0.5rem 0.625rem;
  white-space: pre-wrap;
}

.startup-actions {
  @apply flex items-center gap-2 mt-1;
}

.startup-path {
  @apply text-11 text-text-tertiary;
  font-family: var(--mono);
}
</style>
