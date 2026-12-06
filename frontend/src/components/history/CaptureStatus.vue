<script setup lang="ts">
// The extension's state in a line: a dot and what the capture is doing.
defineProps<{ text: string }>()
</script>

<template>
  <span class="cap-status" role="status">
    <span class="cap-dot"></span>{{ text }}
  </span>
</template>

<style scoped>
@reference "../../style.css";

.cap-status {
  @apply flex flex-none items-center whitespace-nowrap text-13 text-text-tertiary;
  gap: 0.4375rem;
}

.cap-dot {
  @apply status-dot;
  background: var(--text-tertiary);
}
</style>
