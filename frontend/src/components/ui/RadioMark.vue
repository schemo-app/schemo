<script setup lang="ts">
// The round mark of a choice, filled when it is the picked one.
defineProps<{ on: boolean }>()
</script>

<template>
  <span class="radio-mark" :class="{ on }" aria-hidden="true"></span>
</template>

<style scoped>
@reference "../../style.css";

.radio-mark {
  @apply flex-none rounded-full mt-px;
  width: 1rem;
  height: 1rem;
  box-sizing: border-box;
  border: 1px solid var(--border-strong);
  background: var(--bg-panel);
}

.radio-mark.on {
  border: 5px solid var(--accent);
}
</style>
