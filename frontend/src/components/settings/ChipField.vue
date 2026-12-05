<script setup lang="ts">
import { ref } from 'vue'
import Icon from '../ui/Icon.vue'
import { t } from '../../i18n'
import { isCommitEnter } from '../../lib/keys'

// Short words written one at a time: Enter or a comma makes a chip, Backspace on an empty field
// takes the last one back, and leaving the field keeps what was written.
const { values, placeholder } = defineProps<{ values: string[]; placeholder?: string }>()
const emit = defineEmits<{ (e: 'change', values: string[]): void }>()

const draft = ref('')

function addChip() {
  const wanted = draft.value.trim().replace(/,$/, '')
  draft.value = ''
  if (!wanted || values.includes(wanted)) return
  emit('change', [...values, wanted])
}

function remove(value: string) {
  emit('change', values.filter((one) => one !== value))
}

function onKey(event: KeyboardEvent) {
  if (isCommitEnter(event) || event.key === ',') {
    event.preventDefault()
    addChip()
  } else if (event.key === 'Backspace' && !draft.value && values.length) {
    remove(values[values.length - 1])
  }
}
</script>

<template>
  <div class="chips">
    <span v-for="value in values" :key="value" class="chip">
      {{ value }}
      <button type="button" :title="t('settings.chipRemove')" @click="remove(value)">
        <Icon name="X" :size="10" :stroke-width="3" />
      </button>
    </span>
    <input
      v-model="draft"
      type="text"
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      :placeholder="placeholder"
      @keydown="onKey"
      @blur="addChip"
    />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.chips {
  @apply flex flex-wrap items-center gap-1.5 w-full rounded-[0.3125rem];
  min-height: 2.125rem;
  padding: 0.25rem 0.3125rem;
  border: 1px solid var(--border-strong);
  background: var(--bg-inset);
}

.chip {
  @apply inline-flex items-center gap-1 h-6 rounded-[0.25rem] text-13 flex-none;
  padding: 0 0.25rem 0 0.5rem;
  background: var(--bg-hover);
  font-family: var(--mono);
}

.chip button {
  @apply inline-flex items-center justify-center rounded-sm cursor-pointer;
  width: 1.125rem;
  height: 1.125rem;
  border: 0;
  background: transparent;
  color: var(--text-tertiary);
}

.chip button:hover {
  background: var(--bg-active);
  color: var(--text);
}

.chips input {
  @apply flex-1 border-0 outline-none bg-transparent text-13 text-text;
  min-width: 7.5rem;
  height: 1.5rem;
  padding: 0 0.25rem;
  font-family: var(--mono);
}
</style>
