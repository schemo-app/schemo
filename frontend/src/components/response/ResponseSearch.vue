<script setup lang="ts">
import { useTemplateRef } from 'vue'
import { t } from '../../i18n'
import Icon from '../ui/Icon.vue'

// The search line under the response's tabs or over a stream's log. What it searches, and how
// Enter steps through the matches, is the reading's business: the keys go up as they are.
defineProps<{
  placeholder: string
  // What the query found, in words or as "n / total"; empty while there is no query.
  count: string
  // The query found nothing, and the count says so in red.
  missed?: boolean
}>()

const query = defineModel<string>({ required: true })

defineEmits<{
  close: []
  keydown: [event: KeyboardEvent]
}>()

const input = useTemplateRef<HTMLInputElement>('input')

defineExpose({ input })
</script>

<template>
  <div class="resp-search">
    <Icon name="Search" :size="12" class="resp-search-mark" />
    <input
      ref="input"
      v-model="query"
      class="resp-search-input mono"
      :placeholder
      :aria-label="placeholder"
      spellcheck="false"
      autocorrect="off"
      autocapitalize="off"
      @keydown="$emit('keydown', $event)"
    />
    <span v-if="count" class="resp-search-count" :class="{ missed }">{{ count }}</span>
    <button type="button" class="resp-search-close" :title="t('common.close')" @click="$emit('close')">
      <Icon name="X" :size="10" :stroke-width="2.8" />
    </button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.resp-search {
  @apply flex items-center gap-2 flex-none;
  height: 2.375rem;
  padding: 0 0.75rem 0 1rem;
  background: var(--raise);
  border-bottom: 1px solid var(--line2);
}

.resp-search-mark {
  @apply flex-none text-text-tertiary;
}

.resp-search-input {
  @apply flex-1 min-w-0 border-0 outline-none bg-transparent;
  font-family: var(--mono);
  font-size: var(--text-13);
  color: var(--text);
}

.resp-search-input::placeholder {
  color: var(--text-tertiary);
}

.resp-search-count {
  @apply flex-none whitespace-nowrap text-12;
  color: var(--text-tertiary);
}

.resp-search-count.missed {
  color: var(--red-text);
}

.resp-search-close {
  @apply flex flex-none items-center justify-center cursor-pointer border-0 p-0 text-text-tertiary;
  width: 1.5rem;
  height: 1.5rem;
  border-radius: 0.375rem;
  background: transparent;
}

.resp-search-close:hover {
  @apply bg-bg-hover text-text;
}
</style>
