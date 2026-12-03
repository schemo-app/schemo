<script lang="ts">
import * as ICONS from '../../lib/icons'
import { DRAWN } from '../../lib/drawnIcons'

/** Every glyph the window draws, named as the icon library names it. */
export type IconName = keyof typeof ICONS

/** The design's icon sizes: 16 for navigation, 14 for actions, 12 for marks, 20 and 24 for tiles and
 *  empty states, 9 and 10 for chevrons. Each comes with its own stroke, as the design draws it. */
export type IconSize = 9 | 10 | 12 | 14 | 16 | 20 | 24

const STROKE: Partial<Record<IconSize, number>> = { 12: 2.4, 14: 2, 16: 1.8, 20: 1.8, 24: 1.5 }
</script>

<script setup lang="ts">
import { computed } from 'vue'
import { rem } from '../../lib/units'

const props = defineProps<{
  name: IconName
  size?: IconSize
  /** Only the small chevrons take a weight of their own; every other size has the design's. */
  strokeWidth?: number
}>()

const icon = computed(() => ICONS[props.name])
const drawn = computed(() => DRAWN[props.name])
const pixelSize = computed(() => props.size ?? 16)

// The size is in the same unit as everything else, so a glyph grows with the interface. It goes on
// as a style and not as the width/height attributes: those are pixels whatever the root font is.
const box = computed(() => rem(pixelSize.value))

const weight = computed(() => STROKE[pixelSize.value] ?? props.strokeWidth ?? (pixelSize.value === 9 ? 2.8 : 2.6))
</script>

<template>
  <svg
    v-if="drawn"
    viewBox="0 0 24 24"
    :fill="drawn.fill ? 'currentColor' : 'none'"
    :stroke="drawn.fill ? 'none' : 'currentColor'"
    :stroke-width="weight"
    stroke-linecap="round"
    stroke-linejoin="round"
    :style="{ width: box, height: box }"
    aria-hidden="true"
  >
    <component :is="tag" v-for="([tag, attrs], index) in drawn.parts" :key="index" v-bind="attrs" />
  </svg>
  <component
    :is="icon"
    v-else
    :size="pixelSize"
    :stroke-width="weight"
    :style="{ width: box, height: box }"
    aria-hidden="true"
  />
</template>
