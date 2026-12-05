<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import Icon from '../ui/Icon.vue'
import IconButton from '../ui/IconButton.vue'
import { ContextMenuRoot as ContextMenu, ContextMenuTrigger } from 'reka-ui'
import DeleteNodeDialog from './DeleteNodeDialog.vue'
import TreeRowMenu from './TreeRowMenu.vue'
import { methodInkClass, shortMethod } from '../../lib/format'
import { useTreeDrag, type DropTarget } from '../../composables/useTreeDrag'
import {
  acceptsDrop,
  dropPlace,
  flattenTree,
  levelOf,
  returnPlace,
  standsAt,
  type TreeRow as Row,
} from '../../lib/treeRows'
import { useCollectionsStore } from '../../stores/collections'
import { usePublicationsStore } from '../../stores/publications'
import { useWorkspacesStore } from '../../stores/workspaces'
import { useSyncStore } from '../../stores/sync'
import { useToast } from '../../composables/useToast'
import { SyncState } from '../../../bindings/schemo/internal/domain'
import { filterTree } from '../../lib/collectionTree'
import { rem } from '../../lib/units'
import { NEW_REQUEST_METHOD, useTreeEdits } from '../../composables/useTreeEdits'
import { useTreeNavigation } from '../../composables/useTreeNavigation'
import { t } from '../../i18n'

const collections = useCollectionsStore()
const publications = usePublicationsStore()
const workspaces = useWorkspacesStore()
const sync = useSyncStore()
const toast = useToast()

// A linked workspace that has never come down has nothing local yet: its tree is still on the way.
const firstSync = computed(() => {
  const workspace = sync.workspaces.find((one) => one.id === workspaces.activeId)
  return Boolean(workspace?.remoteId) && !workspace?.syncedAt &&
    workspace?.state !== SyncState.SyncPaused && collections.tree.length === 0
})

// The design's placeholder rows: [indent, method bar or 0, name width in %].
const SKELETON_ROWS = [
  [0, 0, 55], [0.875, 0, 40], [1.75, 1, 52], [1.75, 1, 38], [1.75, 1, 46], [0, 0, 48], [0.875, 1, 42], [0.875, 1, 56],
] as const

const shown = computed(() => filterTree(collections.tree, collections.filter))
const visible = computed(() => flattenTree(shown.value, (id) => !!collections.expanded[id]))
// One row takes Tab into the tree, the arrows walk the rest (the tree pattern's roving tabindex).
const focusId = computed(() =>
  visible.value.some((row) => row.id === collections.selectedId) ? collections.selectedId : visible.value[0]?.id ?? null
)

const walkable = computed(() => flattenTree(shown.value, () => true))
const allRows = computed(() => flattenTree(collections.tree, () => true))

function indentDepth(depth: number): string {
  return rem(8 + depth * 22)
}

// A plain click lands in the preview slot; ⌘/Ctrl-click keeps a tab of its own.
async function pick(row: Row, e?: MouseEvent) {
  await collections.select(row.id, !!e && (e.metaKey || e.ctrlKey))
}

const treeEl = useTemplateRef<HTMLElement>('treeEl')

function elementOf(id: string): HTMLElement | null {
  return treeEl.value?.querySelector<HTMLElement>(`[data-id="${id}"]`) ?? null
}

// A move changes the tree of everyone in the workspace, so it is offered back straight away.
async function dropOn(dragged: Row, target: DropTarget) {
  const place = dropPlace(collections.tree, visible.value, dragged, target)
  if (!place || standsAt(dragged, place)) return
  if (!(await collections.move(dragged.id, place.collectionId, place.position))) return
  const back = returnPlace(dragged, place)
  toast.show(t('collections.moved', { name: dragged.name || t('collections.unnamedRequest') }), 'info', {
    label: t('collections.undoMove'),
    run: () => void collections.move(dragged.id, back.collectionId, back.position),
  })
}

// The menu's "Move to" lands where a drag onto the collection would.
function moveTo(row: Row, targetId: string) {
  void dropOn(row, { id: targetId, zone: 'inside' })
}

const moveTargets = computed(() => allRows.value.filter((row) => row.kind === 'collection'))

const { drag, press, swallowClick } = useTreeDrag({
  rows: () => visible.value,
  elementOf,
  accepts: (dragged, collectionId) => acceptsDrop(collections.tree, dragged, collectionId),
  open: (id) => {
    collections.expanded[id] = true
  },
  move: (dragged, target) => void dropOn(dragged, target),
})

function onClickCapture(e: MouseEvent) {
  if (!swallowClick()) return
  e.stopPropagation()
  e.preventDefault()
}

function dropClass(row: Row): Record<string, boolean> {
  const target = drag.value?.target
  return {
    'drop-into': target?.id === row.id && target.zone === 'inside',
    'drop-before': target?.id === row.id && target.zone === 'before',
    'drop-after': target?.id === row.id && target.zone === 'after',
  }
}

useTreeNavigation(collections, {
  rows: () => visible.value,
  walkable: () => walkable.value,
  elementOf,
  pick,
})

const {
  renamingId,
  nameDraft,
  renameInvalid,
  setNameInput,
  onRenameKeydown,
  startRename,
  commitRenameFrom,
  creatingName,
  creatingInvalid,
  setCreatingInput,
  onCreatingKeydown,
  commitCreating,
  creatingAt,
  startCreating,
  addCollection,
  runNode,
  exportNode,
  remove,
  confirming,
  askRemove,
  cancelTop,
} = useTreeEdits(collections, { rows: () => visible.value })

// Sized from the whole tree, so filtering, folding or the new row never shifts the names.
const methodStyle = computed(() => ({
  '--method-chars': allRows.value.reduce(
    (chars, row) => (row.kind === 'request' ? Math.max(chars, shortMethod(row.method).length) : chars),
    creatingAt.value ? shortMethod(NEW_REQUEST_METHOD).length : 0
  ),
}))

// Keeps the row highlighted while its menu is open, however the menu was opened.
const menuRow = ref('')

function onMenuOpen(row: Row, open: boolean) {
  if (open) {
    menuRow.value = row.id
    // Read lazily: the menu is the only place that shows it.
    if (row.kind === 'collection') void publications.mark(row.id)
  } else if (menuRow.value === row.id) menuRow.value = ''
}

// Reka anchors a context menu to the pointer, so the button fakes a right-click at its own corner.
function openMenu(event: MouseEvent) {
  const button = event.currentTarget as HTMLElement
  const box = button.getBoundingClientRect()
  button.closest('.panel-row')?.dispatchEvent(
    new MouseEvent('contextmenu', {
      bubbles: true,
      clientX: box.left,
      clientY: box.bottom + 4,
    })
  )
}

defineExpose({ cancelTop })
</script>

<template>
  <div class="tree-panel">
    <div class="panel-head">
      <span class="panel-title">{{ t('collections.title') }}</span>
      <IconButton
        variant="bare"
        class="panel-add"
        :hint="t('collections.newCollection')"
        :disabled="!workspaces.canWrite"
        @click="addCollection()"
      >
        <Icon name="Plus" :size="16" />
      </IconButton>
    </div>

    <div
      ref="treeEl"
      class="tree-scroll"
      role="tree"
      :aria-label="t('collections.title')"
      :style="methodStyle"
      @click.capture="onClickCapture"
    >
      <div v-if="firstSync" class="tree-skeleton" role="none" :title="t('status.syncing')">
        <div v-for="([indent, method, width], index) in SKELETON_ROWS" :key="index" class="tree-skeleton-row" :style="{ paddingInlineStart: `${0.5 + indent}rem` }">
          <span v-if="method" class="sk tree-skeleton-method"></span>
          <span class="sk tree-skeleton-name" :style="{ width: `${width}%` }"></span>
        </div>
      </div>
      <div v-for="row in visible" :key="row.id" class="tree-node" role="none">
        <ContextMenu @update:open="(open: boolean) => onMenuOpen(row, open)">
          <ContextMenuTrigger as-child>
            <div
              class="panel-row"
              :data-id="row.id"
              :class="{
                'row-collection': row.kind === 'collection',
                active: row.id === collections.selectedId,
                'row-carried': drag?.row.id === row.id,
                'row-menu-open': menuRow === row.id,
                ...dropClass(row),
              }"
              :style="{ paddingInlineStart: indentDepth(row.depth) }"
              role="treeitem"
              :aria-level="row.depth + 1"
              :aria-expanded="row.expandable ? row.expanded : undefined"
              :aria-selected="row.id === collections.selectedId"
              :tabindex="row.id === focusId ? 0 : -1"
              @pointerdown="workspaces.canWrite && press($event, row)"
              @click="pick(row, $event)"
              @keydown.enter="pick(row)"
              @dblclick="startRename(row)"
            >
              <span
                v-if="row.expandable"
                class="caret"
                :class="{ open: row.expanded }"
                @pointerdown.stop
                @click.stop="collections.toggleExpand(row.id)"
              >
                <Icon name="ChevronRight" :size="10" :stroke-width="2.8" />
              </span>
              <span v-else-if="row.kind === 'collection'" class="caret-space"></span>

              <span
                v-if="row.kind === 'collection'"
                class="row-icon"
              >
                <Icon name="Folder" :size="14" />
              </span>

              <span
                v-if="row.kind === 'request'"
                class="panel-method"
                :class="methodInkClass(row.method)"
              >{{ shortMethod(row.method) }}</span>

              <input
                v-if="renamingId === row.id"
                :ref="setNameInput"
                v-model="nameDraft"
                class="row-rename"
                :class="{ invalid: renameInvalid }"
                spellcheck="false"
                autocorrect="off"
                autocapitalize="off"
                @pointerdown.stop
                @click.stop
                @dblclick.stop
                @keydown="onRenameKeydown"
                @blur="commitRenameFrom(row.id)"
              />
              <span v-else class="panel-address" data-fit-title>{{ row.name }}</span>

              <button
                v-if="renamingId !== row.id"
                type="button"
                class="row-more"
                :title="t('collections.moreActions')"
                @pointerdown.stop
                @click.stop="openMenu($event)"
              >
                <Icon name="Ellipsis" :size="14" />
              </button>
            </div>
          </ContextMenuTrigger>

          <TreeRowMenu
            :row
            :targets="moveTargets"
            @new-request="startCreating(levelOf(row))"
            @new-folder="addCollection(row.id)"
            @run-all="runNode(row)"
            @move-to="moveTo(row, $event)"
            @rename="startRename(row)"
            @export="exportNode(row)"
            @remove="askRemove(row)"
          />
        </ContextMenu>

        <div
          v-if="creatingAt && creatingAt.after === row.id"
          class="panel-row row-creating"
          role="treeitem"
          :aria-level="creatingAt.depth + 1"
          :style="{ paddingInlineStart: indentDepth(creatingAt.depth) }"
        >
          <span class="panel-method"></span>
          <input
            :ref="setCreatingInput"
            v-model="creatingName"
            class="row-rename"
            :class="{ invalid: creatingInvalid }"
            spellcheck="false"
            autocorrect="off"
            autocapitalize="off"
            @keydown="onCreatingKeydown"
            @blur="commitCreating"
          />
        </div>

      </div>

      <div v-if="visible.length === 0 && collections.tree.length > 0" class="no-results">{{ t('common.nothingFound') }}</div>
    </div>

    <Teleport to="body">
      <div
        v-if="drag"
        class="drag-ghost"
        :style="{ ...methodStyle, left: `${drag.x + 12}px`, top: `${drag.y + 8}px` }"
      >
        <span
          v-if="drag.row.kind === 'request'"
          class="panel-method"
          :class="methodInkClass(drag.row.method)"
        >{{ shortMethod(drag.row.method) }}</span>
        <span class="panel-address">{{ drag.row.name }}</span>
      </div>
    </Teleport>

    <DeleteNodeDialog
      v-if="confirming"
      :open="true"
      :row="confirming"
      @cancel="confirming = null"
      @confirm="confirming && remove(confirming)"
    />
  </div>
</template>

<style scoped>
@reference "../../style.css";

.tree-panel {
  @apply relative flex flex-col h-full min-h-0;
}

.panel-head :deep(.panel-add) {
  @apply w-6 h-6 rounded-md text-text-tertiary;
}

.panel-head :deep(.panel-add:hover:not(:disabled)) {
  @apply bg-bg-hover text-text;
}

.tree-scroll {
  @apply flex-1 min-h-0 overflow-y-auto flex flex-col gap-px;
  padding: 0 0.5rem 0.5rem;
}

.panel-row {
  @apply relative;
}

.row-menu-open:focus-visible {
  outline: none;
}

.row-menu-open::before {
  content: '';
  position: absolute;
  inset: 0;
  border: 1px solid var(--accent);
  border-radius: inherit;
  pointer-events: none;
}

.row-icon {
  @apply flex-none text-text-secondary;
}

.caret {
  @apply flex-none inline-flex items-center justify-center text-text-tertiary transition-transform duration-150;
  width: 0.875rem;
  height: 1.125rem;
  margin-inline-start: -0.25rem;
}

.caret.open {
  transform: rotate(90deg);
}

.caret-space {
  @apply flex-none;
  width: 0.875rem;
  height: 1.125rem;
  margin-inline-start: -0.25rem;
}

.row-rename {
  @apply flex-1 min-w-0 h-6 box-border text-13 outline-none;
  margin-inline-start: -0.3125rem;
  padding: 0 0.3125rem;
  border-radius: 0.25rem;
  border: 1px solid var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
  background: var(--bg-panel);
  color: var(--text);
}

.row-rename.invalid {
  border-color: color-mix(in srgb, var(--red) 45%, transparent);
  box-shadow: 0 0 0 3px var(--red-soft);
}

.row-creating {
  @apply cursor-default;
}

.tree-skeleton {
  @apply flex flex-col gap-px;
}

.tree-skeleton-row {
  @apply flex flex-none items-center;
  height: 1.75rem;
  gap: 0.5rem;
}

.tree-skeleton-method {
  width: 1.875rem;
  height: 0.5625rem;
  border-radius: 0.25rem;
}

.tree-skeleton-name {
  height: 0.625rem;
  border-radius: 0.3125rem;
}

.no-results {
  @apply pt-4 px-4 text-center text-text-tertiary text-12;
}

.row-carried {
  @apply opacity-40;
}

.drop-before::after,
.drop-after::after {
  content: '';
  @apply absolute start-0 end-0 h-0.5 rounded-full;
  background: var(--accent);
}

.drop-before::after {
  top: -1px;
}

.drop-after::after {
  bottom: -1px;
}

.drop-into {
  @apply bg-accent-soft;
  box-shadow: inset 0 0 0 1px var(--accent);
}

.drag-ghost {
  @apply fixed z-50 flex items-center gap-2 py-1.5 px-2.5 rounded-lg text-text text-13 pointer-events-none;
  background: var(--glass-overlay);
  backdrop-filter: var(--blur-overlay);
  box-shadow: 0 8px 24px rgb(0 0 0 / 0.18);
}

</style>
