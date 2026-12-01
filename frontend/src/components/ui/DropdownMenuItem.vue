<script setup lang="ts">
import { reactiveOmit } from '@vueuse/core'
import { DropdownMenuItem, useForwardProps, type DropdownMenuItemProps } from 'reka-ui'
import Icon, { type IconName } from './Icon.vue'

const props = defineProps<DropdownMenuItemProps & { icon?: IconName; shortcut?: string }>()
const forwarded = useForwardProps(reactiveOmit(props, 'icon', 'shortcut'))
</script>

<template>
  <DropdownMenuItem v-bind="forwarded" class="menu-item">
    <template v-if="icon">
      <span class="menu-mark"><Icon :name="icon" :size="14" :stroke-width="1.8" /></span>
      <span class="menu-label-text cap-line"><slot /></span>
    </template>
    <slot v-else />
    <span v-if="shortcut" class="menu-key">{{ shortcut }}</span>
  </DropdownMenuItem>
</template>
