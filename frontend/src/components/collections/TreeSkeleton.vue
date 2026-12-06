<script setup lang="ts">
import { t } from '../../i18n'

// Placeholder rows while a linked workspace's tree is on its way: [indent, method bar or 0, name width in %].
const SKELETON_ROWS = [
  [0, 0, 55], [0.875, 0, 40], [1.75, 1, 52], [1.75, 1, 38], [1.75, 1, 46], [0, 0, 48], [0.875, 1, 42], [0.875, 1, 56],
] as const
</script>

<template>
  <div class="tree-skeleton" role="none" :title="t('status.syncing')">
    <div v-for="([indent, method, width], index) in SKELETON_ROWS" :key="index" class="tree-skeleton-row" :style="{ paddingInlineStart: `${0.5 + indent}rem` }">
      <span v-if="method" class="sk tree-skeleton-method"></span>
      <span class="sk tree-skeleton-name" :style="{ width: `${width}%` }"></span>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.tree-skeleton {
  @apply flex flex-col gap-px;
}

.tree-skeleton-row {
  @apply flex flex-none items-center;
  height: 1.75rem;
  gap: 0.5rem;
}

.tree-skeleton-method {
  width: 1.875rem;
  height: 0.5625rem;
  border-radius: 0.25rem;
}

.tree-skeleton-name {
  height: 0.625rem;
  border-radius: 0.3125rem;
}
</style>
