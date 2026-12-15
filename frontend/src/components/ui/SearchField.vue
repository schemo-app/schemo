<script setup lang="ts">
import { computed, useAttrs, useTemplateRef } from 'vue'
import Icon from './Icon.vue'

// A search box: the lens, the field, and whatever follows it (a count, a close button). A `toolbar`
// box sits in a page's bar, a `panel` one in a manager or settings pane, and a `navigation` one
// heads a popover's list. The class dresses the box; every other attribute goes to the field.
defineOptions({ inheritAttrs: false })

const { look = 'toolbar' } = defineProps<{
  label: string
  look?: 'toolbar' | 'panel' | 'navigation'
}>()
const query = defineModel<string>({ default: '' })
const input = useTemplateRef<HTMLInputElement>('input')

const attrs = useAttrs()
const fieldAttrs = computed(() => {
  const { class: _class, ...rest } = attrs
  return rest
})

defineExpose({ focus: () => input.value?.focus() })
</script>

<template>
  <label class="search-field" :class="[look, $attrs.class]">
    <Icon name="Search" :size="look === 'panel' ? 14 : 12" class="lens" />
    <input
      ref="input"
      v-model="query"
      :placeholder="label"
      :aria-label="label"
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      v-bind="fieldAttrs"
    />
    <slot />
  </label>
</template>

<style scoped>
@reference "../../style.css";

.search-field {
  @apply flex items-center flex-none min-w-0 text-text-tertiary;
}

.search-field input {
  @apply flex-1 min-w-0 border-0 bg-transparent outline-none p-0 text-text;
  font: inherit;
}

.lens {
  @apply flex-none;
}

.toolbar {
  height: 1.875rem;
  gap: 0.4375rem;
  padding: 0 0.625rem;
  border-radius: 0.4375rem;
  box-shadow: inset 0 0 0 1px var(--border-strong);
}

.panel {
  @apply h-8 gap-2 rounded-lg;
  padding: 0 0.5rem 0 0.625rem;
  background: var(--bg-panel);
  box-shadow: inset 0 0 0 1px var(--border-strong);
  font-size: var(--text-13);
}

.toolbar:focus-within,
.panel:focus-within {
  box-shadow: inset 0 0 0 1px var(--accent);
}

.navigation {
  height: 2.375rem;
  gap: 0.5rem;
  padding: 0 0.75rem;
  box-shadow: inset 0 -1px 0 var(--border);
}
</style>
