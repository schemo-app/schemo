<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import JsonRows from './JsonRows.vue'
import { isContainer, type JsonKind, type JsonNode } from '../../lib/jsonTree'
import { textOf, t } from '../../i18n'

// The same body as the tree draws, listed: every address in the document with what stands there and
// how much of it. A tree is read by walking it; a list is read by scanning it.
const {
  nodes,
  query = '',
  selected = '$',
} = defineProps<{
  nodes: ReadonlyMap<string, JsonNode>
  query?: string
  selected?: string
}>()

const emit = defineEmits<{ inspect: [path: string, event?: MouseEvent] }>()
const rows = computed(() => [...nodes.values()].slice(1))

const needle = computed(() => query.trim().toLowerCase())

function matchesSearch(node: JsonNode): boolean {
  const searched = needle.value
  if (!searched) return false
  if (node.path.toLowerCase().includes(searched)) return true
  return !isContainer(node.kind) && String(node.value).toLowerCase().includes(searched)
}

/** How many rows the query names — the search beside the row counts with it. */
// How many rows the query found, for the search field's counter.
const matches = defineModel<number>('matches', { default: 0 })
watchEffect(() => (matches.value = needle.value ? rows.value.filter(matchesSearch).length : 0))


function sizeOf(node: JsonNode): string {
  if (node.kind === 'object') return textOf('response.jsonFields', node.children.length)
  if (node.kind === 'array') return textOf('response.jsonItems', node.children.length)
  if (node.kind === 'string') return textOf('response.map.chars', String(node.value).length)
  return ''
}

const TYPE_INK: Record<JsonKind, string> = {
  object: 'type-plain',
  array: 'type-plain',
  string: 'type-str',
  number: 'type-num',
  boolean: 'type-type',
  null: 'type-type',
}
</script>

<template>
  <div class="json-map">
    <div class="map-head">
      <span class="map-path-head">{{ t('response.map.path') }}</span>
      <span>{{ t('response.map.type') }}</span>
      <span class="map-size-head">{{ t('response.map.size') }}</span>
    </div>
    <JsonRows :rows :row-height="2" :aria-label="t('response.views.map')" v-slot="{ node }">
      <div
        class="map-row"
        :class="{ selected: node.path === selected, hit: matchesSearch(node) }"
        @click="emit('inspect', node.path)"
        @contextmenu.prevent="emit('inspect', node.path, $event)"
      >
        <span class="map-addr mono">
          <span class="map-parent">{{ node.parent }}</span>{{ node.path.slice(node.parent?.length ?? 0) }}
        </span>
        <span>
          <span class="map-type mono" :class="TYPE_INK[node.kind]">{{ textOf(`inspector.kinds.${node.kind}`) }}</span>
        </span>
        <span class="map-size">{{ sizeOf(node) }}</span>
      </div>
    </JsonRows>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.json-map {
  @apply flex flex-col flex-1 min-h-0;
  padding: 0 1.25rem 1.25rem;
}

.map-head {
  @apply grid flex-none items-center text-text-tertiary;
  grid-template-columns: minmax(0, 1fr) 5.25rem 6rem;
  height: 1.75rem;
  font-size: var(--text-12);
  border-bottom: 1px solid var(--border);
}

.map-path-head {
  padding-inline-start: 0.625rem;
}

.map-size-head {
  text-align: end;
  padding-inline-end: 0.625rem;
}

.map-row {
  @apply grid items-center cursor-default;
  grid-template-columns: minmax(0, 1fr) 5.25rem 6rem;
  height: 2rem;
  border-bottom: 1px solid var(--line2);
}

.map-row:hover {
  background: var(--bg-hover);
}

.map-row.selected {
  background: var(--accent-soft);
}

.map-row.hit {
  background: var(--hit);
}

.map-addr {
  @apply min-w-0 truncate;
  padding-inline-start: 0.625rem;
  font-size: var(--text-13);
}

.map-parent {
  color: var(--text-tertiary);
}

.map-type {
  font-size: var(--text-11);
  padding: 0.125rem 0.4375rem;
  border-radius: 0.3125rem;
  background: var(--bg-hover);
  color: var(--text-secondary);
}

.type-str {
  background: var(--red-soft);
  color: var(--tok-str);
}

.type-num {
  background: var(--accent-soft);
  color: var(--tok-num);
}

.type-type {
  background: var(--accent-soft);
  color: var(--purple);
}

.map-size {
  @apply whitespace-nowrap;
  text-align: end;
  padding-inline-end: 0.625rem;
  font-size: var(--text-12);
  color: var(--text-tertiary);
}
</style>
