<script setup lang="ts">
// Where a service stands, at the top of its pane: a lamp, what it is, a line about it, and the
// control that changes it in the slot.
defineProps<{ title: string; note: string; lamp: 'off' | 'live' | 'warn' }>()
</script>

<template>
  <div class="status">
    <span class="lamp" :class="lamp"></span>
    <span class="text">
      <span class="title">{{ title }}</span>
      <span class="note">{{ note }}</span>
    </span>
    <slot />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.status {
  @apply flex items-center gap-3 border border-border rounded-[0.625rem];
  padding: 0.875rem 1rem;
}

.lamp {
  @apply flex-none block rounded-full;
  width: 0.5rem;
  height: 0.5rem;
  background: var(--text-tertiary);
}

.lamp.live {
  background: var(--green-text);
}

.lamp.warn {
  background: var(--warn-dot);
}

.text {
  @apply flex-1 min-w-0 flex flex-col;
  gap: 0.125rem;
}

.title {
  @apply text-14 font-semibold;
}

.note {
  @apply text-12 text-text-tertiary;
  line-height: 1.45;
}
</style>
