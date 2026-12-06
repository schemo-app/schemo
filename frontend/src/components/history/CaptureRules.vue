<script setup lang="ts">
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { useSetting } from '../../composables/useSettings'
import CaptureFiltersSheet from './CaptureFiltersSheet.vue'

// The capture rules in a line under the list, and the sheet that edits them.
const filters = useSetting('captureFilters')
const filtersOpen = ref(false)

const rules = computed(() => {
  const hosts = filters.value.hosts ?? []
  const onOff = (on: boolean) => (on ? t('capture.skipped') : t('capture.kept'))
  return [
    { label: t('extension.hosts'), value: hosts.length ? hosts.join(', ') : t('extension.hostsAll') },
    { label: t('extension.skipStatic'), value: onOff(filters.value.static) },
    { label: t('extension.skipAnalytics'), value: onOff(filters.value.analytics) },
  ]
})
</script>

<template>
  <div class="cap-rules">
    <span
      v-for="rule in rules"
      :key="rule.label"
      class="truncate"
    >
      {{ rule.label }}: <span class="text-text-secondary">{{ rule.value }}</span>
    </span>
    <span class="flex-1 min-w-0"></span>
    <button type="button" class="cap-link" @click="filtersOpen = true">{{ t('capture.editRules') }}</button>
  </div>
  <CaptureFiltersSheet v-if="filtersOpen" @close="filtersOpen = false" @saved="filtersOpen = false" />
</template>

<style scoped>
@reference "../../style.css";

.cap-link {
  @apply flex-none border-none bg-transparent text-accent cursor-pointer whitespace-nowrap text-13 p-0;
}

.cap-link:hover {
  text-decoration: underline;
}

.cap-rules {
  @apply flex items-center flex-none text-text-tertiary text-13 min-w-0;
  height: 2.5rem;
  gap: 1.375rem;
  padding: 0 1.5rem;
  border-top: 1px solid var(--border);
}
</style>
