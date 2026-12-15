<script setup lang="ts">
import { DropdownMenuItemIndicator, DropdownMenuRadioItem } from 'reka-ui'
import Icon from './Icon.vue'

// One of a list in a menu, of which one is current: whatever leads the row (a dot, an avatar), its
// label, a hint (or a mark of the caller's in its slot), and the tick on the current one. It sits in a DropdownMenuRadioGroup, which knows
// the current value and tells assistive technology which one it is.
defineProps<{ value: string; hint?: string; disabled?: boolean }>()
</script>

<template>
  <DropdownMenuRadioItem :value :disabled class="menu-item">
    <slot name="lead" />
    <span class="menu-label-text cap-line"><slot /></span>
    <slot name="hint"><span v-if="hint" class="menu-choice-hint">{{ hint }}</span></slot>
    <span class="menu-choice-check">
      <DropdownMenuItemIndicator><Icon name="Check" :size="12" /></DropdownMenuItemIndicator>
    </span>
  </DropdownMenuRadioItem>
</template>
