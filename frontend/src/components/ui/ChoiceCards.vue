<script setup lang="ts" generic="Option extends { value: string }">
import { RadioGroupItem, RadioGroupRoot } from 'reka-ui'

// Cards of which one is picked, as a radio group: the arrow keys move and pick, and assistive
// technology hears which card is the picked one. What a card shows is the caller's, in the slot;
// `columns` lays them out side by side, one under another otherwise.
const { options, label, columns = 1, disabled = false } = defineProps<{
  options: readonly Option[]
  label: string
  columns?: number
  disabled?: boolean
}>()
const model = defineModel<string>({ required: true })
</script>

<template>
  <RadioGroupRoot
    v-model="model"
    class="choice-cards"
    :style="{ '--columns': columns }"
    :aria-label="label"
    :disabled
  >
    <RadioGroupItem
      v-for="option in options"
      :key="option.value"
      :value="option.value"
      class="choice-card"
      :class="{ on: option.value === model }"
    >
      <slot :option :on="option.value === model" />
    </RadioGroupItem>
  </RadioGroupRoot>
</template>

<style scoped>
@reference "../../style.css";

.choice-cards {
  @apply grid gap-2.5;
  grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
}

.choice-card {
  @apply flex items-start gap-2.5 text-start cursor-pointer rounded-[0.625rem] bg-bg-panel;
  font: inherit;
  padding: 0.6875rem 0.75rem;
  border: 1px solid var(--border);
}

.choice-card:hover {
  border-color: var(--border-strong);
}

.choice-card.on {
  border-color: var(--accent);
  background: var(--sel-card);
  box-shadow: var(--ring-accent);
}

.choice-card:disabled {
  @apply opacity-50 cursor-default;
}
</style>
