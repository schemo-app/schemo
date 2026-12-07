<script setup lang="ts">
import { computed } from 'vue'
import type { SchemaField } from '../../../bindings/schemo/internal/domain'
import MarkdownText from '../ui/MarkdownText.vue'
import { constraints, typeLabel, type SchemaWords } from '../../lib/schema'
import { t } from '../../i18n'

// The fields an API description declares for a body or an answer, read-only: the body and the
// example beside them are what a person edits, and an update from the description rewrites these.
const { fields, lead = '' } = defineProps<{
  fields: SchemaField[]
  /** What the description says of the whole, such as what a status means. */
  lead?: string
}>()

const words = computed<SchemaWords>(() => ({
  values: t('request.schema.values'),
  byDefault: t('request.schema.default'),
  atLeast: t('request.schema.atLeast'),
  atMost: t('request.schema.atMost'),
  range: t('request.schema.range'),
  length: t('request.schema.length'),
  items: t('request.schema.items'),
}))

// A nested field is shown under its parent: the path before its own name is the indent.
const entries = computed(() => fields.map((field) => {
  const at = Math.max(field.name.lastIndexOf('.'), -1)
  return {
    key: field.name,
    within: at >= 0 ? field.name.slice(0, at + 1) : '',
    name: at >= 0 ? field.name.slice(at + 1) : field.name,
    type: typeLabel(field.schema),
    required: !!field.schema.required,
    nullable: !!field.schema.nullable,
    deprecated: !!field.schema.deprecated,
    description: field.description ?? '',
    limits: constraints(field.schema, words.value),
  }
}))
</script>

<template>
  <div class="fields">
    <MarkdownText v-if="lead" class="fields-lead" :text="lead" />
    <ul class="fields-list" :aria-label="t('request.schema.fields')">
      <li v-for="entry in entries" :key="entry.key" class="field">
        <div class="field-line">
          <code class="field-name mono" :class="{ 'is-deprecated': entry.deprecated }"
            ><span v-if="entry.within" class="field-within">{{ entry.within }}</span>{{ entry.name }}</code>
          <span v-if="entry.type" class="field-type mono">{{ entry.type }}</span>
          <span v-if="entry.required" class="field-flag is-required">{{ t('request.schema.required') }}</span>
          <span v-if="entry.nullable" class="field-flag">{{ t('request.schema.nullable') }}</span>
          <span v-if="entry.deprecated" class="field-flag is-deprecated">{{ t('request.schema.deprecated') }}</span>
        </div>
        <MarkdownText v-if="entry.description" class="field-description" :text="entry.description" />
        <p v-if="entry.limits.length" class="field-limits">{{ entry.limits.join(' · ') }}</p>
      </li>
    </ul>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.fields {
  @apply flex flex-col flex-auto min-w-0 min-h-0 overflow-auto;
  gap: 0.75rem;
  padding: 0.75rem 1.25rem 1rem;
}

.fields-lead {
  @apply text-13;
}

.fields-list {
  @apply flex flex-col;
  gap: 0.625rem;
  margin: 0;
  padding: 0;
  list-style: none;
}

.field {
  @apply flex flex-col min-w-0;
  gap: 0.25rem;
}

.field-line {
  @apply flex flex-wrap items-baseline min-w-0;
  gap: 0.375rem 0.5rem;
}

.field-name {
  @apply text-12 text-text;
  overflow-wrap: anywhere;
}

.field-within {
  @apply text-text-tertiary;
}

.field-name.is-deprecated {
  text-decoration: line-through;
}

.field-type,
.field-limits {
  @apply text-12 text-text-tertiary;
  margin: 0;
}

.field-description {
  @apply text-12;
}

.field-flag {
  @apply text-11 font-medium text-text-secondary;
  padding: 0 0.3125rem;
  border-radius: 0.25rem;
  background: var(--bg-hover);
}

.field-flag.is-required {
  color: var(--orange-text);
  background: color-mix(in oklch, var(--orange) 16%, transparent);
}

.field-flag.is-deprecated {
  color: var(--red-text);
  background: color-mix(in oklch, var(--red) 14%, transparent);
}

@media (forced-colors: active) {
  .field-flag {
    border: 1px solid CanvasText;
  }
}
</style>
