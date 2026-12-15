<script setup lang="ts">
import { computed } from 'vue'
import Confirm from '../ui/Confirm.vue'
import { useSheetLines } from '../../composables/useSheetLines'
import { useEnvironmentsStore } from '../../stores/environments'
import { t } from '../../i18n'

// Asks before an environment is deleted or merged into another.
const { into = null } = defineProps<{ into?: string | null }>()

const emit = defineEmits<{ (e: 'close'): void; (e: 'confirm'): void }>()

const environments = useEnvironmentsStore()
const { gone, kept } = useSheetLines()

const env = computed(() => environments.envOf(environments.editedEnvId))
const target = computed(() => environments.envOf(into))
const blocks = computed(() => Object.values(env.value?.collections ?? {}).filter((vars) => vars.length).length)

const names = computed(() => ({ from: env.value?.name ?? '', into: target.value?.name ?? '' }))

const rows = computed(() =>
  target.value
    ? [
        gone(names.value.from, t('environments.mergeSheetFromNote')),
        kept(names.value.into, t('environments.mergeSheetIntoNote')),
      ]
    : [
        gone(t('environments.deleteSheetVariables', { n: env.value?.vars.length ?? 0 })),
        gone(t('environments.deleteSheetBlocks', { n: blocks.value })),
        kept(t('environments.globals')),
      ]
)
</script>

<template>
  <Confirm
    :title="target ? t('environments.mergeSheetTitle', names) : t('environments.deleteSheetTitle', names)"
    :description="target ? t('environments.mergeSheetSub', names) : t('environments.deleteSheetSub')"
    :rows
    :action="target ? t('environments.merge') : t('common.delete')"
    :tone="target ? 'primary' : 'danger'"
    @close="emit('close')"
    @confirm="emit('confirm')"
  />
</template>

