<script setup lang="ts">
// The extension that is not there, in a line: a hollow dot and the words.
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
  box-shadow: inset 0 0 0 1.5px var(--text-tertiary);
}
</style>
