<script setup lang="ts">
defineProps<{ title: string; hint?: string; spaced?: boolean }>()
</script>

<template>
  <div class="head" :class="{ spaced }">
    <span class="head-title" :title="hint">{{ title }}</span>
    <slot />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.head {
  @apply flex items-baseline text-text-tertiary;
  height: 1.75rem;
  gap: 0.375rem;
  font-size: var(--text-12);
}

.head.spaced {
  height: auto;
  padding-top: 0.875rem;
  line-height: 1.75rem;
}

.head-title {
  @apply text-text-secondary;
  font-weight: 600;
}
</style>
