<script setup lang="ts">
import { useTemplateRef } from 'vue'
import Icon from './Icon.vue'

// The search row at the top of a navigation popover; other attributes go to the input.
defineOptions({ inheritAttrs: false })

defineProps<{ label: string }>()
const query = defineModel<string>({ default: '' })
const input = useTemplateRef<HTMLInputElement>('input')

defineExpose({ focus: () => input.value?.focus() })
</script>

<template>
  <label class="navigation-popover-search">
    <Icon name="Search" :size="12" />
    <input ref="input" v-model="query" v-bind="$attrs" :placeholder="label" :aria-label="label" spellcheck="false" autocorrect="off" autocapitalize="off" />
    <slot />
  </label>
</template>
