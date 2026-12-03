<script setup lang="ts">
import ChangeSign from '../ui/ChangeSign.vue'
import type { ChangeNote } from '../../lib/publicationText'
import { methodInkClass } from '../../lib/format'

// What a page is missing, one request a row.
defineProps<{ notes: ChangeNote[] }>()
</script>

<template>
  <div v-for="(row, at) in notes" :key="at" class="change">
    <ChangeSign :sign="row.sign" :tone="row.tone" class="change-sign" />
    <span v-if="row.method" class="change-method" :class="methodInkClass(row.method)">{{ row.method }}</span>
    <span class="change-name">{{ row.name }}</span>
    <span class="change-what" :title="row.what">{{ row.what }}</span>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.change {
  @apply flex items-baseline;
  height: 2.125rem;
  line-height: 2.125rem;
  margin: 0 -0.625rem;
  padding: 0 0.625rem;
  gap: 0.625rem;
  border-radius: 0.5rem;
}

.change:hover {
  background: var(--bg-hover);
}

.change-sign {
  align-self: center;
}

.change-method {
  @apply flex-none;
  width: 3rem;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 550;
}

.change-name {
  @apply min-w-0 truncate;
  flex: 1 1 5rem;
}

.change-what {
  @apply min-w-0 truncate text-text-tertiary;
  flex: 0 1 auto;
  font-size: var(--text-13);
}
</style>
