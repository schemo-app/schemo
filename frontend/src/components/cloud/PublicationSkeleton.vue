<script setup lang="ts">
import { t } from '../../i18n'

// A page's tab while its details are read: the summary's two columns, or rows for the other tabs.
// The lengths are uneven, so the placeholder does not read as a ruled grid.
defineProps<{ summary: boolean }>()
</script>

<template>
  <div v-if="summary" class="summary" :title="t('publications.loadingStats')">
    <div class="main">
      <span class="sk headline"></span>
      <span class="sk line standing"></span>
      <div v-for="width in [30, 22, 36]" :key="width" class="change">
        <span class="sk sign"></span>
        <span class="sk line method"></span>
        <span class="sk line" :style="{ width: `${width}%` }"></span>
      </div>
    </div>
    <div class="rail">
      <span class="sk line title"></span>
      <div v-for="width in [70, 40]" :key="width" class="row">
        <span class="sk line method"></span>
        <span class="sk line" :style="{ width: `${width}%` }"></span>
      </div>
      <span class="sk total"></span>
      <span class="sk chart"></span>
      <span class="sk line title opened"></span>
      <div v-for="width in [60, 50, 56]" :key="width" class="row">
        <span class="sk line method"></span>
        <span class="sk line" :style="{ width: `${width}%` }"></span>
      </div>
    </div>
  </div>
  <div v-else class="list" :title="t('publications.loading')">
    <div v-for="width in [38, 52, 30, 46, 34, 42]" :key="width" class="list-row">
      <span class="sk line lead"></span>
      <span class="sk line" :style="{ width: `${width}%` }"></span>
      <span class="sk tail"></span>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.summary {
  @apply flex flex-1;
}

.main {
  @apply flex flex-1 flex-col min-w-0;
  padding: 1.375rem 2rem 2rem 1.5rem;
}

.rail {
  @apply flex flex-none flex-col;
  width: 18.75rem;
  padding: 1.375rem 1.5rem 2rem 1.25rem;
  border-inline-start: 1px solid var(--border);
}

@container publication (max-width: 42.5rem) {
  .summary {
    @apply flex-col;
  }

  .main {
    flex: none;
  }

  .rail {
    width: auto;
    padding-inline-start: 1.5rem;
    border-inline-start: 0;
    border-top: 1px solid var(--border);
  }
}

.line {
  @apply flex-none;
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.headline {
  width: 15rem;
  height: 0.875rem;
  margin-bottom: 0.625rem;
  border-radius: 0.375rem;
}

.standing {
  width: 20rem;
  max-width: 100%;
  margin-bottom: 1rem;
}

.change {
  @apply flex items-center;
  height: 3.25rem;
  gap: 0.75rem;
  border-top: 1px solid var(--line2);
}

.sign {
  width: 1rem;
  height: 1rem;
  border-radius: 0.25rem;
}

.method {
  width: 2.125rem;
}

.title {
  width: 4.375rem;
  margin-bottom: 0.75rem;
}

.title.opened {
  width: 5.625rem;
  margin-top: 1.875rem;
}

.row {
  @apply flex items-center;
  height: 1.875rem;
  gap: 0.625rem;
  border-top: 1px solid var(--line2);
}

.total {
  width: 6.875rem;
  height: 1.375rem;
  margin: 1.875rem 0 0.75rem;
  border-radius: 0.375rem;
}

.chart {
  height: 2.25rem;
  border-radius: 0.25rem;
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
  margin-inline-start: auto;
  border-radius: 0.25rem;
}
</style>
