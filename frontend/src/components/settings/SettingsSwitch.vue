<script setup lang="ts">
import SettingsRow from './SettingsRow.vue'
import Switch from '../ui/Switch.vue'

// A row whose one control is a switch, named by the row's title.
defineProps<{ title: string; note?: string; alarm?: boolean; disabled?: boolean }>()
const model = defineModel<boolean>({ required: true })
</script>

<template>
  <SettingsRow :title :note :alarm>
    <Switch :model-value="model" :disabled :aria-label="title" @update:model-value="model = !!$event" />
  </SettingsRow>
</template>
