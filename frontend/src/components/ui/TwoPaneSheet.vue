<script setup lang="ts">
import { DialogTitle } from 'reka-ui'
import Dialog from './Dialog.vue'

// A manager over the window: a list beside what is picked in it, each pane with its own header, so
// the title is only read out. Escape first cancels what is being edited, if `cancelTop` takes it;
// a click outside does nothing, since a half-made edit is not to be lost to a miss.
const { cancelTop } = defineProps<{
  title: string
  cancelTop?: () => boolean
}>()

const emit = defineEmits<{ close: [] }>()

function onEscape(event: KeyboardEvent) {
  if (cancelTop?.()) event.preventDefault()
}
</script>

<template>
  <Dialog
    :open="true"
    tone="cover"
    class="flex overflow-hidden w-[calc(100vw-3rem)] h-[min(37.5rem,calc(100vh-3rem))] [--dialog-max-width:57.5rem]"
    @update:open="(value) => !value && emit('close')"
    @escape-key-down="onEscape"
    @pointer-down-outside.prevent
  >
    <DialogTitle class="sr-only">{{ title }}</DialogTitle>
    <slot />
    <slot name="over" />
  </Dialog>
</template>
