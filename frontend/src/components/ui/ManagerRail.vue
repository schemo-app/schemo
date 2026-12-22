<script setup lang="ts">
import { computed, useTemplateRef } from 'vue'
import Icon from './Icon.vue'
import type { IconName } from './Icon.vue'
import { useRowOrder } from '../../composables/useRowOrder'

// The left side of a manager window: every row is a tile and two lines, a name and what it holds.
// A tile is the row's letter on its colour, or an icon on the plain chip for what nobody named.
interface RailRow {
  id: string | null
  name: string
  meta: string
  active: boolean
  readonly?: boolean
  initial?: string
  tint?: string
  icon?: IconName
  checked?: boolean
  checkedHint?: string
  readonlyHint?: string
  hint?: string
  fixed?: boolean
}

const { rows, newLabel, title, empty = '', canCreate = true, reorderable = false } = defineProps<{
  rows: RailRow[]
  newLabel: string
  title: string
  /** What the rail says while it has no rows. */
  empty?: string
  canCreate?: boolean
  reorderable?: boolean
}>()

const emit = defineEmits<{
  (e: 'select', id: string | null): void
  (e: 'create'): void
  (e: 'move', id: string, position: number): void
}>()

const pinned = computed(() => rows.filter((row) => row.fixed))
const ordered = computed(() => rows.filter((row) => !row.fixed))

const list = useTemplateRef<HTMLElement>('list')
const { press, states } = useRowOrder({
  rows: () => ordered.value.map((row) => ({ id: row.id ?? '' })),
  table: list,
  move: async (id, position) => emit('move', id, position),
})

function grab(event: PointerEvent, row: RailRow, index: number) {
  if (reorderable && row.id) press(event, row.id, index)
}
</script>

<template>
  <div class="sheet-side">
    <div class="rail-title">{{ title }}</div>
    <div class="side-rows">
      <template v-for="(group, at) in [pinned, ordered]" :key="at">
        <div :ref="at === 1 ? 'list' : undefined" class="side-group">
          <button
            v-for="(row, index) in group"
            :key="row.id ?? '_'"
            type="button"
            class="side-row"
            :class="[{ active: row.active }, at === 1 ? states[index]?.class : {}]"
            :style="at === 1 ? states[index]?.style : undefined"
            :data-kv="row.id ?? undefined"
            :title="row.hint"
            @pointerdown="at === 1 && grab($event, row, index)"
            @click="emit('select', row.id)"
          >
            <span v-if="row.icon" class="tile plain"><Icon :name="row.icon" :size="14" /></span>
            <span v-else class="tile" :style="{ background: row.tint }">{{ row.initial }}</span>
            <span class="side-text">
              <span class="side-name">{{ row.name }}</span>
              <span class="side-meta">{{ row.meta }}</span>
            </span>
            <span v-if="row.readonly" class="side-mark" :title="row.readonlyHint"><Icon name="Lock" :size="12" /></span>
            <span v-if="row.checked" class="side-mark checked" :title="row.checkedHint"><Icon name="Check" :size="12" /></span>
          </button>
        </div>
      </template>
      <p v-if="!rows.length && empty" class="side-empty">{{ empty }}</p>
    </div>

    <div v-if="canCreate" class="side-create">
      <button type="button" class="side-new" @click="emit('create')">
        <span class="side-new-mark"><Icon name="Plus" :size="14" /></span>
        <span class="cap-line">{{ newLabel }}</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.sheet-side {
  @apply flex-none flex flex-col min-h-0 border-e;
  width: 236px;
  background: var(--bg-sidebar);
  border-color: var(--border);
}

.rail-title {
  @apply flex items-center flex-none font-semibold text-14;
  height: 52px;
  padding: 0 16px;
}

.side-rows {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col;
  padding: 0 8px 10px;
  gap: 2px;
}

.side-group {
  @apply flex flex-col flex-none;
  gap: 2px;
}

/* The pinned row stands apart from the ones that can be reordered. */
.side-group:first-child:not(:empty)::after {
  content: '';
  height: 1px;
  margin: 4px 8px 2px;
  background: var(--border);
}

.side-row {
  @apply flex items-center flex-none w-full text-start border-0 bg-transparent cursor-pointer text-text text-13;
  height: 48px;
  gap: 10px;
  padding: 0 8px;
  border-radius: 8px;
  font: inherit;
  --wails-draggable: no-drag;
}

.side-row:hover,
.side-row.active {
  @apply bg-bg-hover;
}

/* The list clips what stands out of it, the first row's ring too. */
.side-row:focus-visible {
  outline-offset: -2px;
}

.side-row.row-carried {
  opacity: 0.6;
}

.tile {
  @apply letter-square w-5.5 h-5.5 rounded-md;
  font-size: var(--text-12);
}

.tile.plain {
  @apply text-text-secondary;
  background: var(--chip);
}

.side-text {
  @apply flex-1 min-w-0 flex flex-col gap-px;
}

.side-name {
  @apply font-medium fade-end;
}

.side-row.active .side-name {
  @apply font-semibold;
}

.side-meta {
  @apply text-12 text-text-tertiary fade-end;
}

.side-mark {
  @apply flex flex-none text-text-tertiary;
}

.side-mark.checked {
  @apply text-text-secondary;
}

.side-empty {
  @apply m-0 text-12 text-text-tertiary;
  padding: 10px 8px;
  line-height: 1.5;
}

.side-create {
  @apply flex-none;
  padding: 8px;
}

.side-new {
  @apply flex items-center w-full h-7 px-2 border-0 rounded-[0.4375rem] cursor-pointer bg-transparent
         text-text-secondary text-13;
  gap: 10px;
  font: inherit;
}

.side-new:hover {
  @apply bg-bg-hover text-text;
}

.side-new-mark {
  @apply flex justify-center flex-none;
  width: 22px;
}
</style>
