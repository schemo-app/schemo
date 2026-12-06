<script setup lang="ts">
import { computed } from 'vue'
import Segment from '../ui/Segment.vue'
import SpecItem from './SpecItem.vue'
import type { Item } from '../../../bindings/schemo/internal/convert/merge'
import { t } from '../../i18n'

// The spec's changes, each one checked to take it or not; a conflict also chooses which side wins,
// one by one or all at once.
const { rows, conflicted } = defineProps<{ rows: Item[]; conflicted: string[] }>()
const checked = defineModel<Set<string>>('checked', { required: true })
const takeFile = defineModel<Set<string>>('takeFile', { required: true })
const expanded = defineModel<Set<string>>('expanded', { required: true })

const allSides = computed(() => {
  const taken = conflicted.filter((id) => takeFile.value.has(id)).length
  if (taken === 0) return 'mine'
  return taken === conflicted.length ? 'file' : ''
})

function resolveAll(side: string) {
  takeFile.value = side === 'file' ? new Set(conflicted) : new Set()
}

function toggle(set: Set<string>, id: string, on = !set.has(id)) {
  const next = new Set(set)
  if (on) next.add(id)
  else next.delete(id)
  return next
}
</script>

<template>
  <div class="list">
    <div class="list-head">
      <span class="list-title">{{ t('spec.changes') }}</span>
      <span>{{ rows.length }}</span>
      <span v-if="conflicted.length" class="resolve-all">
        {{ t('spec.allConflicts') }}
        <Segment
          size="xs"
          :grow="false"
          :options="[
            { value: 'mine', label: t('spec.mine') },
            { value: 'file', label: t('spec.incoming') },
          ]"
          :value="allSides"
          @pick="resolveAll"
        />
      </span>
    </div>
    <div class="-mx-2.5">
      <SpecItem
        v-for="item in rows"
        :key="item.id"
        :item
        :checked="checked.has(item.id)"
        :open="expanded.has(item.id)"
        :take-file="takeFile.has(item.id)"
        @toggle="checked = toggle(checked, item.id)"
        @expand="expanded = toggle(expanded, item.id)"
        @resolve="takeFile = toggle(takeFile, item.id, $event)"
      />
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.list {
  @apply flex flex-col flex-none;
  gap: 0.25rem;
}

.list-head {
  @apply flex items-baseline;
  gap: 0.375rem;
  color: var(--text-tertiary);
  font-size: var(--text-12);
}

.list-title {
  @apply font-semibold;
}

.resolve-all {
  @apply flex items-center ms-auto;
  gap: 0.5rem;
}
</style>
