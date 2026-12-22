<script setup lang="ts">
import { computed } from 'vue'
import Confirm from '../ui/Confirm.vue'
import { useHistoryReach } from '../../composables/useHistoryReach'
import { useSheetLines } from '../../composables/useSheetLines'
import { useSheetNotice } from '../../composables/useSheetNotice'
import { History } from '../../../bindings/schemo/internal/request'
import { formatBytes, t } from '../../i18n'

// What is about to be thrown away, in the two numbers that say how much of it there is.
const { count, bytes } = defineProps<{ count: number; bytes: number }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'cleared'): void }>()

const { gone } = useSheetLines()
const { withNotice } = useSheetNotice()
const { known, reach } = useHistoryReach()

const rows = computed(() => [
  gone(
    t('counts.requests', count),
    t('settings.clearSize', { size: formatBytes(bytes) }),
    t('settings.clearTag')
  ),
])

async function clear() {
  await withNotice(() => History.ClearAll())
  // Either way the panel reads its numbers again: a call that failed leaves the history as it
  // was, and one that worked leaves none of it.
  emit('cleared')
}
</script>

<template>
  <Confirm
    :title="t('settings.clearHistory')"
    :description="t('settings.clearHistorySub')"
    :rows
    :action="t('settings.clearAction')"
    :disabled="!known"
    @close="emit('close')"
    @confirm="clear"
  >
    <p v-if="reach" class="reach">{{ reach }}</p>
  </Confirm>
</template>

<style scoped>
@reference "../../style.css";

.reach {
  @apply m-0 text-13 font-semibold;
  color: var(--red-text);
  line-height: 1.5;
}
</style>
