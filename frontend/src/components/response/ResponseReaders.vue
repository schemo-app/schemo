<script setup lang="ts">
import { defineAsyncComponent, useTemplateRef } from 'vue'
import type { JsonApiDocument } from '../../lib/jsonapi'
import type { JsonNode } from '../../lib/jsonTree'
import type { InlineReadings } from '../../lib/reading'
import type { BodyView } from '../../lib/responseView'
import type { ViewerLanguage } from '../../lib/viewerLanguage'
import type { Stepper } from '../../composables/useResponseSearch'
import JsonApiSteps from './JsonApiSteps.vue'
import JsonApiTree from '../json/JsonApiTree.vue'
import JsonMap from '../json/JsonMap.vue'
import JsonTable from '../json/JsonTable.vue'
import JsonTree from '../json/JsonTree.vue'
import SchemaMap from '../json/SchemaMap.vue'

const RawViewer = defineAsyncComponent(() => import('./RawViewer.vue'))

// The body of a text answer in the reading picked for it: the table of a JSON array, the tree (a
// JSON:API document's own one, under the steps through its pages), the map, or the raw text. Each
// reports what the query found: a count in `matches`, or the match it stands on in `stats`.
defineProps<{
  reader: BodyView
  // The JSON:API document the body is, if it is one.
  doc: JsonApiDocument | null
  nodes: ReadonlyMap<string, JsonNode>
  arrays: JsonNode[]
  collapsed: Record<string, boolean>
  selected: string
  readings: InlineReadings
  highlightKey: string | null
  query: string
  // The raw reading's text, formatted when the formatting is on, and its language.
  text: string
  language: ViewerLanguage
  url: string
  // A line under the reading when the answer came back with nothing to read.
  hint: string
}>()

const matches = defineModel<number>('matches', { required: true })

const emit = defineEmits<{
  inspect: [path: string, event?: MouseEvent]
  toggle: [path: string]
  reveal: [path: string]
  highlight: [key: string]
  openResource: [key: string]
  follow: [url: string]
  stats: [stats: { count: number; index: number }]
}>()

type MapExport = {
  exportFormats: readonly { id: string; label: string }[]
  exportText: (format: string) => string
}

const stepper = useTemplateRef<Stepper>('stepper')
const schemaMap = useTemplateRef<MapExport>('schemaMap')

// The row's search steps through the reading's matches, and its copy offers the map's exports.
defineExpose({ stepper, schemaMap })
</script>

<template>
  <div
    class="resp-content"
    :class="{ 'resp-viewport': reader === 'table' || (!doc && reader !== 'raw') }"
  >
    <JsonTable
      v-if="reader === 'table'"
      v-model:matches="matches"
      :arrays
      :selected
      :query
      @inspect="(path, event) => emit('inspect', path, event)"
    />
    <template v-else-if="reader === 'tree'">
      <!-- A JSON:API answer keeps the steps through its pages over the tree: they are where
           the reader goes next, not something done to the reading. -->
      <template v-if="doc">
        <JsonApiSteps :doc :url @follow="emit('follow', $event)" />
        <div class="resp-inner">
          <JsonApiTree
            :doc
            :query
            :highlight-key
            :readings
            @select="emit('highlight', $event)"
            @inspect="(path, event) => emit('inspect', path, event)"
            @fetch="emit('follow', $event)"
          />
        </div>
      </template>
      <JsonTree
        v-else
        ref="stepper"
        :nodes
        :readings
        :query
        :collapsed
        :selected
        @inspect="(path, event) => emit('inspect', path, event)"
        @toggle="emit('toggle', $event)"
        @reveal="emit('reveal', $event)"
        @stats="emit('stats', $event)"
      />
    </template>
    <template v-else-if="reader === 'map'">
      <SchemaMap
        v-if="doc"
        ref="schemaMap"
        v-model:matches="matches"
        :doc
        :highlight-key
        :query
        @select="emit('openResource', $event)"
        @fetch="emit('follow', $event)"
      />
      <JsonMap
        v-else
        ref="stepper"
        :nodes
        :query
        :selected
        @inspect="(path, event) => emit('inspect', path, event)"
        @stats="emit('stats', $event)"
      />
    </template>
    <RawViewer
      v-else
      ref="stepper"
      :text
      :language
      :query
      @stats="emit('stats', $event)"
    />

    <div v-if="hint" class="resp-hint">{{ hint }}</div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.resp-content {
  @apply flex-1 min-h-0 overflow-auto;
}

.resp-viewport {
  @apply flex flex-col overflow-hidden;
}

.resp-inner {
  @apply flex-1 min-h-0 overflow-auto;
}

.resp-hint {
  @apply text-text-tertiary;
  padding: 0.875rem 1.25rem;
}
</style>
