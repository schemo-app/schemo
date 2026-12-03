<script setup lang="ts">
import { computed } from 'vue'
import ConfirmSheet from '../ui/ConfirmSheet.vue'
import { useSheetLines } from '../../composables/useSheetLines'
import { useCookiesStore } from '../../stores/cookies'
import { t } from '../../i18n'

// What is about to go, before it goes: the domain's cookies and the block on its writes. Other domains
// are not listed, since nothing suggests they would go.
const emit = defineEmits<{ (e: 'close'): void; (e: 'confirm'): void }>()

const cookies = useCookiesStore()
const { gone } = useSheetLines()

const rows = computed(() => [
  gone(t('counts.cookies', cookies.rows.length)),
  ...(cookies.blocked ? [gone(t('cookies.deleteSheetBlock'))] : []),
])
</script>

<template>
  <ConfirmSheet
    :title="t('cookies.deleteDomain')"
    :sub="t('cookies.deleteSheetSub')"
    :rows
    :action="t('common.delete')"
    @close="emit('close')"
    @confirm="emit('confirm')"
  />
</template>
