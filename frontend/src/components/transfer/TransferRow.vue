<script setup lang="ts">
import Icon, { type IconName } from '../ui/Icon.vue'
import logoUrl from '../../assets/logo.svg'

// A line of a transfer's list: a tile with the format's mark, its name, and what it says of itself.
// What stands at the end — the tick of the chosen one — is the caller's. A list with nothing to choose
// leaves `active` out, and the line is then a plain button.
const { active = undefined } = defineProps<{ mark: IconName | 'logo'; name: string; hint: string; active?: boolean }>()
</script>

<template>
  <button type="button" class="row" :class="{ active }" :aria-pressed="active">
    <span class="tile">
      <img v-if="mark === 'logo'" class="logo" :src="logoUrl" alt="" draggable="false" />
      <Icon v-else :name="mark" :size="20" />
    </span>
    <span class="name">{{ name }}</span>
    <span class="hint">{{ hint }}</span>
    <slot />
  </button>
</template>

<style scoped>
@reference "../../style.css";

.row {
  @apply flex items-center w-full border-0 text-start;
  height: 2.5rem;
  gap: 0.6875rem;
  padding: 0 0.625rem;
  border-radius: 0.5rem;
  background: transparent;
  cursor: default;
}

.row:hover,
.row.active {
  background: var(--bg-hover);
}

.tile {
  @apply flex items-center justify-center flex-none;
  width: 1.625rem;
  height: 1.625rem;
  color: var(--text-secondary);
}

/* The asset leaves room around its square for a shadow: at this size the square is the design's 18px. */
.logo {
  width: 1.375rem;
  height: 1.375rem;
}

.name {
  @apply flex-1 min-w-0 font-medium;
}

.hint {
  @apply flex-none;
  color: var(--text-tertiary);
  font-size: var(--text-12);
}
</style>
