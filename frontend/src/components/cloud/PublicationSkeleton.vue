<script setup lang="ts">
import { rem } from '../../lib/units'
import { t } from '../../i18n'

// A page's tab while its details are read: the summary's own blocks, or rows for the other tabs.
defineProps<{ summary: boolean }>()

// Uneven lengths, as the design draws them, so the placeholder does not read as a ruled grid.
const BARS = [
  30, 42, 26, 48, 38, 55, 44, 36, 60, 52, 40, 66, 58, 47, 70,
  62, 50, 74, 68, 57, 80, 72, 61, 84, 77, 66, 88, 82, 70, 92,
]
const TICKS = [60, 60, 40]
const BLOCKS = [
  { title: 150, rows: [40, 32, 46, 28, 38] },
  { title: 120, rows: [36, 30, 42] },
  { title: 80, rows: [44, 34, 40] },
]
const ROWS = [38, 52, 30, 46, 34, 42]
</script>

<template>
  <div v-if="summary" class="summary" :title="t('publications.loadingStats')">
    <span class="sk address"></span>
    <div class="grid">
      <div class="views">
        <div class="head"><span class="sk line" :style="{ width: rem(120) }"></span></div>
        <span class="sk total"></span>
        <div class="columns">
          <span v-for="(height, at) in BARS" :key="at" class="sk column" :style="{ height: rem(height) }"></span>
        </div>
        <div class="ticks">
          <span v-for="(width, at) in TICKS" :key="at" class="sk tick" :style="{ width: rem(width) }"></span>
        </div>
      </div>
      <div v-for="(block, at) in BLOCKS" :key="at" class="block">
        <div class="head"><span class="sk line" :style="{ width: rem(block.title) }"></span></div>
        <div v-for="(width, row) in block.rows" :key="row" class="row">
          <span class="sk line method"></span>
          <span class="sk line" :style="{ width: `${width}%` }"></span>
          <span class="gap"></span>
          <span class="sk track"></span>
        </div>
      </div>
    </div>
  </div>
  <div v-else class="list" :title="t('publications.loading')">
    <div v-for="(width, at) in ROWS" :key="at" class="list-row">
      <span class="sk line lead"></span>
      <span class="sk line" :style="{ width: `${width}%` }"></span>
      <span class="gap"></span>
      <span class="sk tail"></span>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.summary {
  @apply flex flex-col;
  gap: 1.25rem;
}

.address {
  width: 100%;
  height: 2.125rem;
  border-radius: 0.5rem;
}

.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, max(340px, calc(50% - 1.25rem))), 1fr));
  gap: 1.5rem 2.5rem;
  align-items: start;
}

.views {
  @apply flex flex-col;
  gap: 0.625rem;
}

.head {
  @apply flex items-center;
  height: 1.75rem;
}

.line {
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.total {
  width: 6.875rem;
  height: 1.625rem;
  border-radius: 0.375rem;
}

.columns {
  @apply flex items-end;
  height: 6rem;
  gap: 3px;
}

.column {
  flex: 1 1 0;
  min-width: 0;
  border-radius: 2px;
}

.ticks {
  @apply flex justify-between;
}

.tick {
  height: 0.5rem;
  border-radius: 0.25rem;
}

.block {
  @apply flex flex-col;
}

.row {
  @apply flex items-center;
  height: 2rem;
  gap: 0.75rem;
}

.method {
  width: 2.125rem;
}

.gap {
  @apply flex-1;
}

.track {
  width: 4rem;
  height: 0.25rem;
  border-radius: 2px;
}

.list {
  @apply flex flex-col;
}

.list-row {
  @apply flex items-center;
  height: 2.75rem;
  gap: 0.875rem;
  box-shadow: inset 0 -1px 0 var(--line2);
}

.lead {
  width: 2.5rem;
}

.tail {
  width: 4.5rem;
  height: 0.5rem;
  border-radius: 0.25rem;
}
</style>
