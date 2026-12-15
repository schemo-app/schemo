<script setup lang="ts">
import { ref } from 'vue'
import Icon from '../ui/Icon.vue'
import TokenInput from '../ui/TokenInput.vue'
import PaneSelect from './PaneSelect.vue'
import { textOf, t } from '../../i18n'
import type { Auth, Field, Scheme } from '../../../bindings/schemo/internal/domain'
import { isComposing } from '../../lib/keys'

// A scheme's fields as rows of label and value, as the request and collection auth panes draw them.
const { scheme, auth } = defineProps<{
  scheme: Scheme | null
  auth: Auth
}>()

const emit = defineEmits<{
  update: [key: string, value: string]
  commit: []
}>()

const revealed = ref<Record<string, boolean>>({})

function valueOf(field: Field): string {
  return valueAt(field.key)
}

// What the person typed, or the scheme's default while they have not.
function valueAt(key: string): string {
  return auth.fields?.[key] ?? scheme?.fields?.find((field) => field.key === key)?.default ?? ''
}

function placeholderOf(field: Field): string | undefined {
  return field.placeholder ? textOf(field.placeholder) : undefined
}

const fields = () => (scheme?.fields ?? []).filter(shown)

function shown(field: Field): boolean {
  if (!field.when) return true
  return (field.when.values ?? []).includes(valueAt(field.when.key))
}

function choiceLabel(field: Field): string {
  const option = field.options?.find((option) => option.value === valueOf(field))
  return option ? textOf(option.label) : valueOf(field)
}

function choose(field: Field, value: string) {
  emit('update', field.key, value)
  emit('commit')
}
</script>

<template>
  <div class="fields">
    <label v-for="field in fields()" :key="field.key" class="field">
      <span class="label">{{ textOf(field.label) }}</span>

      <div v-if="field.kind === 'password'" class="veiled">
        <input
          :type="revealed[field.key] ? 'text' : 'password'"
          :value="valueOf(field)"
          :placeholder="placeholderOf(field)"
          :class="{ mono: field.mono }"
          spellcheck="false"
          autocorrect="off"
          autocapitalize="off"
          autocomplete="off"
          @input="emit('update', field.key, ($event.target as HTMLInputElement).value)"
          @blur="emit('commit')"
          @keydown.enter.prevent="!isComposing($event) && emit('commit')"
        />
        <button
          type="button"
          class="eye"
          :aria-label="t('request.auth.reveal')"
          @click="revealed[field.key] = !revealed[field.key]"
        >
          <Icon name="Eye" :size="12" />
        </button>
      </div>

      <span v-else-if="field.kind === 'select'" class="choice">
        <PaneSelect
          variant="cell"
          :label="choiceLabel(field)"
          :options="[(field.options ?? []).map((option) => ({ key: option.value, label: textOf(option.label) }))]"
          :current="valueOf(field)"
          @select="choose(field, $event)"
        />
      </span>

      <TokenInput
        v-else-if="field.kind === 'textarea'"
        multiline
        class="value area"
        :class="{ mono: field.mono }"
        :value="valueOf(field)"
        :placeholder="placeholderOf(field)"
        @input="emit('update', field.key, $event)"
        @blur="emit('commit')"
        @keydown.enter.meta.prevent="emit('commit')"
      />

      <TokenInput
        v-else
        class="value"
        :class="{ mono: field.mono }"
        :type="field.kind === 'number' ? 'number' : 'text'"
        :value="valueOf(field)"
        :placeholder="placeholderOf(field)"
        autocomplete="off"
        @input="emit('update', field.key, $event)"
        @blur="emit('commit')"
        @keydown.enter.prevent="!isComposing($event) && emit('commit')"
      />

      <span v-if="field.hint" class="hint">{{ textOf(field.hint) }}</span>
    </label>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.fields {
  @apply flex flex-col items-stretch;
}

.field {
  @apply grid items-center min-w-0;
  grid-template-columns: 11.25rem minmax(0, 1fr);
  min-height: 3.25rem;
  border-bottom: 1px solid var(--line2);
}

.label {
  @apply self-start text-13 text-text-secondary;
  grid-row: span 2;
  padding: 0.5rem 0.5rem 0.5625rem 0;
}

.hint {
  grid-column: 2;
  padding: 0 0.5rem 0.25rem;
  color: var(--text-tertiary);
  font-size: var(--text-11);
  line-height: 1.4;
}

.veiled,
.value,
.choice {
  @apply relative flex items-center;
  margin: 0.25rem 0;
  width: calc(100% + 1rem);
}

.veiled input,
.value :deep(.token-text) {
  @apply w-full box-border text-text text-13;
  height: 2rem;
  padding: 0 0.625rem;
  font: inherit;
  font-size: var(--text-13);
}

.area :deep(.token-text) {
  line-height: 1.75rem;
}

.veiled input,
.value :deep(.token-field) {
  border: 0;
  border-radius: 0.5rem;
  outline: none;
  background: var(--raise);
  box-shadow: inset 0 0 0 1px var(--line2);
  resize: none;
}

.veiled input:hover:not(:focus),
.value :deep(.token-field:hover:not(:focus)) {
  background: var(--bg-inset);
}

.veiled input:focus,
.value :deep(.token-field:focus) {
  background: var(--bg-inset);
  box-shadow: var(--ring-accent-inset);
}

.veiled input::placeholder,
.value :deep(.token-field::placeholder) {
  color: var(--text-tertiary);
}

.mono :deep(.token-text),
.veiled input.mono {
  font-family: var(--mono);
}

.veiled input {
  padding-inline-end: 1.75rem;
}

.veiled input[type='password']::-ms-reveal,
.veiled input[type='password']::-ms-clear {
  display: none;
}

.eye {
  @apply absolute flex items-center justify-center border-none bg-transparent cursor-pointer text-text-tertiary;
  inset-inline-end: 0.25rem;
  inset-block: 0;
  margin-block: auto;
  width: 1.25rem;
  height: 1.25rem;
  border-radius: 0.3125rem;
  padding: 0;
}

.eye:hover {
  background: var(--bg-hover);
  color: var(--text);
}
</style>
