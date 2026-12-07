<script setup lang="ts">
import { computed } from 'vue'
import type { CollectionNode, Row, SchemaField } from '../../../bindings/schemo/internal/domain'
import MarkdownText from '../ui/MarkdownText.vue'
import StatusBadge from '../ui/StatusBadge.vue'
import { constraints, declares, typeLabel, type SchemaWords } from '../../lib/schema'
import { t } from '../../i18n'

// What the API description a request was imported from says of it, read-only beside its own
// description: the parameters, the fields of the body and of each answer. It is shown as text, so a
// reader neither hovers nor opens anything to learn a type.
const { node } = defineProps<{ node: CollectionNode }>()

const words = computed<SchemaWords>(() => ({
  values: t('request.schema.values'),
  byDefault: t('request.schema.default'),
  atLeast: t('request.schema.atLeast'),
  atMost: t('request.schema.atMost'),
  range: t('request.schema.range'),
  length: t('request.schema.length'),
  items: t('request.schema.items'),
}))

interface Entry {
  key: string
  name: string
  type: string
  required: boolean
  deprecated: boolean
  nullable: boolean
  description: string
  limits: string[]
}

const fromRow = (row: Row, where: string): Entry => ({
  key: `${where}:${row.id || row.name}`,
  name: row.name,
  type: typeLabel(row.schema),
  required: !!row.schema?.required,
  deprecated: !!row.schema?.deprecated,
  nullable: !!row.schema?.nullable,
  description: row.description ?? '',
  limits: constraints(row.schema, words.value),
})

const fromField = (field: SchemaField): Entry => ({
  key: field.name,
  name: field.name,
  type: typeLabel(field.schema),
  required: !!field.schema.required,
  deprecated: !!field.schema.deprecated,
  nullable: !!field.schema.nullable,
  description: field.description ?? '',
  limits: constraints(field.schema, words.value),
})

const shown = computed(() => declares(node))

const parameters = computed(() => [
  ...(node.pathParams ?? []).filter((row) => row.schema).map((row) => fromRow(row, 'path')),
  ...(node.params ?? []).filter((row) => row.schema).map((row) => fromRow(row, 'query')),
])

const body = computed(() => (node.bodyFields ?? []).map(fromField))

// Each status once, with what it means and its fields; its examples live on the Examples tab.
const responses = computed(() => {
  const seen = new Set<number>()
  return (node.responses ?? []).flatMap((one) => {
    const status = one.status ?? 0
    if (seen.has(status)) return []
    seen.add(status)
    return [{ status, description: one.description || one.name || '', fields: (one.fields ?? []).map(fromField) }]
  })
})
</script>

<template>
  <section v-if="shown" class="schema" :aria-labelledby="`schema-${node.id}`">
    <h2 :id="`schema-${node.id}`" class="schema-title">
      {{ t('request.schema.title') }}
      <span v-if="node.deprecated" class="schema-flag is-deprecated">{{ t('request.schema.deprecated') }}</span>
    </h2>

    <template v-for="group in [
      { key: 'parameters', title: t('request.schema.parameters'), entries: parameters },
      { key: 'body', title: t('request.schema.body'), entries: body },
    ]" :key="group.key">
      <template v-if="group.entries.length">
        <h3 class="schema-heading">{{ group.title }}</h3>
        <ul class="schema-list">
          <li v-for="entry in group.entries" :key="entry.key" class="schema-entry">
            <div class="schema-line">
              <code class="schema-name mono" :class="{ 'is-deprecated': entry.deprecated }">{{ entry.name }}</code>
              <span v-if="entry.type" class="schema-type mono">{{ entry.type }}</span>
              <span v-if="entry.required" class="schema-flag is-required">{{ t('request.schema.required') }}</span>
              <span v-if="entry.nullable" class="schema-flag">{{ t('request.schema.nullable') }}</span>
              <span v-if="entry.deprecated" class="schema-flag is-deprecated">{{ t('request.schema.deprecated') }}</span>
            </div>
            <MarkdownText v-if="entry.description" class="schema-description" :text="entry.description" />
            <p v-if="entry.limits.length" class="schema-limits">{{ entry.limits.join(' · ') }}</p>
          </li>
        </ul>
      </template>
    </template>

    <template v-if="responses.length">
      <h3 class="schema-heading">{{ t('request.schema.responses') }}</h3>
      <ul class="schema-list">
        <li v-for="response in responses" :key="response.status" class="schema-entry">
          <div class="schema-line">
            <StatusBadge :status="response.status" />
            <span class="schema-meaning">{{ response.description }}</span>
            <span v-if="response.status === 204" class="schema-type">{{ t('request.schema.noContent') }}</span>
          </div>
          <ul v-if="response.fields.length" class="schema-list is-nested">
            <li v-for="entry in response.fields" :key="entry.key" class="schema-entry">
              <div class="schema-line">
                <code class="schema-name mono" :class="{ 'is-deprecated': entry.deprecated }">{{ entry.name }}</code>
                <span v-if="entry.type" class="schema-type mono">{{ entry.type }}</span>
                <span v-if="entry.nullable" class="schema-flag">{{ t('request.schema.nullable') }}</span>
              </div>
              <MarkdownText v-if="entry.description" class="schema-description" :text="entry.description" />
            </li>
          </ul>
        </li>
      </ul>
    </template>
  </section>
</template>

<style scoped>
@reference "../../style.css";

.schema {
  @apply flex flex-col flex-none;
  gap: 0.5rem;
  padding: 0.875rem 1.25rem 1.25rem;
  border-block-start: 1px solid var(--border);
}

.schema-title {
  @apply flex items-center text-13 font-semibold text-text;
  gap: 0.5rem;
  margin: 0;
}

.schema-heading {
  @apply text-12 font-medium text-text-secondary;
  margin: 0.5rem 0 0;
}

.schema-list {
  @apply flex flex-col;
  gap: 0.625rem;
  margin: 0;
  padding: 0;
  list-style: none;
}

.schema-list.is-nested {
  margin-block-start: 0.5rem;
  padding-inline-start: 1rem;
  border-inline-start: 1px solid var(--border);
}

.schema-entry {
  @apply flex flex-col min-w-0;
  gap: 0.25rem;
}

.schema-line {
  @apply flex flex-wrap items-baseline min-w-0;
  gap: 0.375rem 0.5rem;
}

.schema-name {
  @apply text-12 text-text;
  overflow-wrap: anywhere;
}

.schema-name.is-deprecated {
  text-decoration: line-through;
}

.schema-type,
.schema-limits {
  @apply text-12 text-text-tertiary;
  margin: 0;
}

.schema-meaning {
  @apply text-13 text-text;
}

.schema-description {
  @apply text-12;
}

.schema-flag {
  @apply text-11 font-medium text-text-secondary;
  padding: 0 0.3125rem;
  border-radius: 0.25rem;
  background: var(--bg-hover);
}

.schema-flag.is-required {
  color: var(--orange-text);
  background: color-mix(in oklch, var(--orange) 16%, transparent);
}

.schema-flag.is-deprecated {
  color: var(--red-text);
  background: color-mix(in oklch, var(--red) 14%, transparent);
}

@media (forced-colors: active) {
  .schema-flag {
    border: 1px solid CanvasText;
  }
}
</style>
