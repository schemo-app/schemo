<script setup lang="ts">
import { computed } from 'vue'
import Icon from './Icon.vue'
import type { MarkdownHeading } from '../../lib/markdown'
import { t } from '../../i18n'

// Beside the read document: its headings, indented by level from the shallowest one, and the
// sections it could still have, each added with a click.
const { headings } = defineProps<{
  headings: MarkdownHeading[]
  suggestions: { title: string; text: string }[]
}>()

const emit = defineEmits<{
  jump: [index: number]
  add: [section: { title: string; text: string }]
}>()

const shallowestLevel = computed(() => headings.reduce((low, head) => Math.min(low, head.level), 3))
</script>

<template>
  <div class="doc-toc" data-toc>
    <span class="doc-toc-title">{{ t('request.docs.onPage') }}</span>
    <button
      v-for="(head, i) in headings"
      :key="i"
      type="button"
      class="doc-toc-item"
      :class="{ lead: head.level === shallowestLevel }"
      :style="{ paddingInlineStart: `calc(0.5rem + ${(head.level - shallowestLevel) * 12}px)` }"
      @click="emit('jump', i)"
    >
      {{ head.label }}
    </button>
    <template v-if="suggestions.length">
      <span class="doc-toc-title doc-toc-add">{{ t('request.docs.addToPage') }}</span>
      <button
        v-for="section in suggestions"
        :key="section.title"
        type="button"
        class="doc-toc-item doc-toc-suggestion"
        @click="emit('add', section)"
      >
        <Icon name="Plus" :size="12" />
        {{ section.title }}
      </button>
    </template>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.doc-toc {
  flex: 0 0 11.25rem;
  position: sticky;
  top: 0;
  align-self: flex-start;
  display: flex;
  flex-direction: column;
  gap: 0.0625rem;
  padding-top: 0.125rem;
}

@container (max-width: 45rem) {
  .doc-toc {
    display: none !important;
  }
}

.doc-toc-title {
  @apply text-text-tertiary;
  font-size: var(--text-12);
  padding: 0 0.5rem 0.3125rem;
}

.doc-toc-item {
  @apply block cursor-default border-0 bg-transparent text-start text-text-secondary;
  padding: 0.25rem 0.5rem;
  border-radius: 0.3125rem;
  font-family: inherit;
  font-size: var(--text-13);
  line-height: 1.35;
}

.doc-toc-item.lead {
  @apply text-text;
}

.doc-toc-add {
  padding-top: 1rem;
}

.doc-toc-suggestion {
  @apply flex items-center text-accent cursor-pointer;
  gap: 0.3125rem;
}

.doc-toc-item:hover {
  @apply text-text;
  background: var(--bg-hover);
}
</style>
