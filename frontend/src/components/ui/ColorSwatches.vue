<script setup lang="ts">
import { RadioGroupItem, RadioGroupRoot } from 'reka-ui'

// A row of colours of which one is picked, as a radio group: each swatch is named by its label, and
// the arrow keys move along the row. `ground` is what the ring around the picked one is cut from.
const { size = 'md' } = defineProps<{
  colors: readonly string[]
  tints: Record<string, string>
  labels?: Record<string, string>
  value: string
  label?: string
  ground?: string
  disabled?: boolean
  size?: 'md' | 'lg'
}>()

const emit = defineEmits<{ (e: 'pick', color: string): void }>()
</script>

<template>
  <RadioGroupRoot
    class="swatches"
    orientation="horizontal"
    :model-value="value"
    :aria-label="label"
    :disabled
    @update:model-value="(color) => emit('pick', String(color))"
  >
    <RadioGroupItem
      v-for="color in colors"
      :key="color"
      :value="color"
      class="swatch"
      :class="[size, { chosen: value === color }]"
      :title="labels?.[color]"
      :aria-label="labels?.[color]"
      :style="{ background: tints[color], '--tint': tints[color], '--ground': ground }"
    />
  </RadioGroupRoot>
</template>

<style scoped>
@reference "../../style.css";

.swatches {
  @apply flex items-center gap-2 h-8.5;
}

.swatch {
  @apply w-5 h-5 flex-none rounded-full border-0 p-0 cursor-pointer;
}

.swatch.lg {
  width: 1.375rem;
  height: 1.375rem;
}

.swatch:disabled {
  @apply opacity-50 cursor-default;
}

.swatch.chosen {
  box-shadow:
    0 0 0 2px var(--ground, var(--bg-panel)),
    0 0 0 4px var(--tint);
}
</style>
