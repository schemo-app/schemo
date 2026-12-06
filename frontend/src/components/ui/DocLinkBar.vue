<script setup lang="ts">
import { useTemplateRef, watch } from 'vue'
import { t } from '../../i18n'
import { isCommitEnter } from '../../lib/keys'

// A bar rather than a dialog, so the editor keeps its selection while the URL is typed. The field
// takes the focus with the URL selected, ready to be typed over.
const url = defineModel<string>({ required: true })

const emit = defineEmits<{
  apply: []
  cancel: []
}>()

const input = useTemplateRef<HTMLInputElement>('input')

watch(input, (field) => {
  field?.focus()
  field?.select()
}, { flush: 'post' })

function onKey(event: KeyboardEvent) {
  if (isCommitEnter(event)) {
    event.preventDefault()
    emit('apply')
  }
  if (event.key === 'Escape') {
    // Escape closes the bar alone; the editor stays open under it.
    event.stopPropagation()
    emit('cancel')
  }
}
</script>

<template>
  <div class="doc-link-bar">
    <span class="doc-link-label">{{ t('request.docs.link') }}</span>
    <input
      ref="input"
      v-model="url"
      class="doc-link-input"
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      placeholder="https://"
      @keydown="onKey"
    />
    <button type="button" class="doc-link-cancel" @click="emit('cancel')">
      {{ t('common.cancel') }}
    </button>
    <button type="button" class="doc-link-apply" @click="emit('apply')">
      {{ t('request.docs.apply') }}
    </button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.doc-link-bar {
  @apply flex flex-none items-center;
  height: 2.5rem;
  gap: 0.5rem;
  padding: 0 0.75rem 0 1rem;
  background: var(--raise);
  border-bottom: 1px solid var(--line2);
}

.doc-link-label {
  @apply flex-none text-text-secondary;
  font-size: var(--text-12);
}

.doc-link-input {
  @apply flex-1 min-w-0;
  height: 1.75rem;
  box-sizing: border-box;
  border: 0;
  outline: none;
  border-radius: 0.4375rem;
  background: var(--bg);
  box-shadow: var(--ring-accent-inset);
  padding: 0 0.625rem;
  font-family: var(--mono);
  font-size: var(--text-13);
  color: var(--text);
}

.doc-link-cancel {
  @apply flex-none cursor-pointer border-0 bg-transparent text-text-secondary;
  height: 1.75rem;
  padding: 0 0.625rem;
  border-radius: 0.4375rem;
  font-family: inherit;
  font-size: var(--text-13);
}

.doc-link-cancel:hover {
  background: var(--bg-hover);
}

.doc-link-apply {
  @apply flex-none cursor-pointer border-0 font-semibold text-text;
  height: 1.75rem;
  padding: 0 0.75rem;
  border-radius: 0.4375rem;
  background: var(--chip);
  font-family: inherit;
  font-size: var(--text-13);
}

.doc-link-apply:hover {
  background: var(--bg-hover);
}
</style>
