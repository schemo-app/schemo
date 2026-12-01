<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { TabKind } from '../../../bindings/schemo/internal/domain'
import { useTabsStore } from '../../stores/tabs'
import { useRecordsStore } from '../../stores/records'
import { useCollectionsStore } from '../../stores/collections'
import { contentOf, nodeOf } from '../../stores/content'
import { methodInkClass } from '../../lib/format'
import { tabView } from '../../lib/tabView'
import { findCollection } from '../../lib/collectionTree'
import { useCommands } from '../../composables/useCommands'
import { useSlotDrag } from '../../composables/useSlotDrag'
import { useTabRow } from '../../composables/useTabRow'
import { useInlineName } from '../../composables/useTreeEdits'
import { saveRequest } from '../../lib/intents'
import { t } from '../../i18n'
import Icon from '../ui/Icon.vue'
import AppTabSwitcher from './AppTabSwitcher.vue'
import ContextMenuContent from '../ui/ContextMenuContent.vue'
import ContextMenuItem from '../ui/ContextMenuItem.vue'
import ContextMenuSeparator from '../ui/ContextMenuSeparator.vue'
import { ContextMenuRoot as ContextMenu, ContextMenuTrigger } from 'reka-ui'
import type { Tab } from '../../../bindings/schemo/internal/domain'

const tabs = useTabsStore()
const records = useRecordsStore()
const collections = useCollectionsStore()
const { hint } = useCommands()

const hovered = ref('')
const menuId = ref('')
const menuAnchor = ref<HTMLElement>()

// WebKit needs native menu cancellation during dispatch. Reka's trigger awaits nextTick before
// checking defaultPrevented, so open the controlled menu here rather than relying on that handler.
function openTabMenu(event: MouseEvent, id: string) {
  event.preventDefault()
  event.stopPropagation()
  menuAnchor.value = event.currentTarget as HTMLElement
  menuId.value = id
}

function updateTabMenu(id: string, open: boolean) {
  if (open) menuId.value = id
  else if (menuId.value === id) {
    menuId.value = ''
    menuAnchor.value = undefined
  }
}

const isCompactTab = (tab: (typeof tabs.tabs)[number]) => tab.pinned || tab.kind === TabKind.TabKindCollections
const ordered = computed(() => [
  ...tabs.tabs.filter(isCompactTab),
  ...tabs.tabs.filter((tab) => !isCompactTab(tab)),
])
const stripEl = useTemplateRef<HTMLElement>('stripEl')
const { tabW, tiny, compact, visibleIds, hiddenCount, hold, release } = useTabRow({
  tabs: () => ordered.value.map((tab) => ({ id: tab.id, compact: isCompactTab(tab) })),
  activeId: () => tabs.activeId,
  strip: stripEl,
})
const movable = computed(() => ordered.value.filter((tab) => !isCompactTab(tab) && visibleIds.value.has(tab.id)))

const { drag, settle, noAnim, press, offsetOf } = useSlotDrag({
  axis: 'x',
  ids: () => movable.value.map((tab) => tab.id),
  size: () => tabW.value + 2,
  drop: async (id, to) => {
    const onto = movable.value[to]?.id
    if (onto) await tabs.move(id, onto)
  },
})

// Renaming a tab renames its node, so the tree and the tab stay in step.
interface Renaming {
  id: string
  ref: string
  title: string
}

const {
  target: renaming,
  draft: renameDraft,
  setInput: setRenameInput,
  open: openRename,
  commit: commitNamed,
  cancel: cancelRename,
} = useInlineName<Renaming>(async (tab, name) => {
  if (name !== tab.title && tab.ref) await collections.rename(tab.ref, name)
})

function startRename(entry: { tab: Pick<Tab, 'id' | 'ref'>; node: unknown; title: string }) {
  if (!entry.node) return
  openRename({ id: entry.tab.id, ref: entry.tab.ref ?? '', title: entry.title }, entry.title)
}

// An emptied name leaves the tab as it was.
function commitRename() {
  if (renameDraft.value.trim()) void commitNamed()
  else cancelRename()
}

// Where a tab stands while another is carried: slid aside, lifted, or settling into its slot.
function dragState(index: number, id: string) {
  const off = offsetOf(index, id)
  const settling = settle.value?.id === id
  return {
    transform: off !== 0 ? `translateX(${off}px)` : undefined,
    lifted: drag.value?.idx === index && !settling,
    settling,
  }
}

const allViews = computed(() =>
  ordered.value.map((tab, position) => {
    const instance = contentOf(tab.id)
    const draft =
      instance && instance.kind === TabKind.TabKindRequest
        ? { method: instance.draft.method.value, url: instance.draft.url.value, protocol: instance.draft.protocol.value }
        : null
    const view = tabView(tab, {
      tree: collections.tree,
      records: records.records,
      // A tab that was never shown has no draft yet; its record or kind stands in.
      draft,
    })
    const node = nodeOf(tab.id)
    const active = tab.id === tabs.activeId
    const carried = drag.value
    const over = hovered.value === tab.id && !carried
    const dirty = instance?.kind === TabKind.TabKindRequest && instance.dirty.value
    const closeOk = !carried && !tab.pinned && (active || (over && !compact.value))
    const fixed = isCompactTab(tab)
    const lift = fixed ? null : dragState(movable.value.findIndex((one) => one.id === tab.id), tab.id)
    return {
      tab,
      fixed,
      active,
      dirty,
      draft,
      node: node?.node ?? null,
      ...view,
      pinEnd: fixed && !isCompactTab(ordered.value[position + 1] ?? { pinned: false, kind: TabKind.TabKindRequest }),
      pill: over && !active,
      showIcon: fixed || !(tiny.value && active),
      showTitle: !fixed && !tiny.value,
      showX: !fixed && closeOk && !(dirty && !over),
      showDot: !fixed && dirty && !(over && closeOk) && !(tiny.value && !active),
      lifted: !!lift?.lifted,
      settling: !!lift?.settling,
      style: lift ? { width: `${tabW.value}px`, transform: lift.transform } : undefined,
    }
  })
)

const views = computed(() => allViews.value.filter((entry) => visibleIds.value.has(entry.tab.id)))
const switcherEntries = computed(() => allViews.value.map((entry) => ({
  id: entry.tab.id,
  title: entry.title,
  method: entry.method,
  icon: entry.icon,
  preview: !!entry.tab.preview,
  dirty: entry.dirty,
  pinned: entry.tab.pinned,
  sub: entry.node ? findCollection(collections.tree, entry.node.collectionId)?.name ?? '' : '',
})))

// Pressing activates the tab and may also start a drag.
function onTabDown(event: PointerEvent, id: string) {
  if (event.button !== 0 || event.ctrlKey) return
  void tabs.activate(id)
  const at = movable.value.findIndex((tab) => tab.id === id)
  if (at >= 0) press(event, id, at)
}

// Widths are held until the pointer leaves, so closing a tab does not reflow the rest under it.
function closeTab(id: string) {
  hold()
  void tabs.close(id)
}

function openTab() {
  release()
  void tabs.newTab()
}

function leaveStrip() {
  if (!drag.value) release()
  hovered.value = ''
}

// The save panel belongs to the request on screen, so the tab is shown first.
async function saveToCollection(id: string) {
  await tabs.activate(id)
  void saveRequest.trigger()
}

function reveal(entry: (typeof views.value)[number]) {
  if (entry.tab.kind === TabKind.TabKindCollections || entry.tab.ref) {
    collections.reveal(entry.tab.ref ?? '')
    return
  }
  if (entry.tab.record) void tabs.openHistory()
}

// Stopped here because the window header below takes a double click as zoom.
function onTabDbl(entry: (typeof views.value)[number], event: MouseEvent) {
  event.stopPropagation()
  if (entry.tab.preview) void tabs.keep(entry.tab.id)
  else startRename(entry)
}

const closeHint = computed(() =>
  hint('closeTab') ? `${t('tabs.closeTab')} · ${hint('closeTab')}` : t('tabs.closeTab')
)
</script>

<template>
  <div ref="stripEl" class="tab-strip" :class="{ tiny, 'no-anim': noAnim }" @mouseleave="leaveStrip">
    <div class="tab-scroll">
      <ContextMenu
        v-for="entry in views"
        :key="entry.tab.id"
        :open="menuId === entry.tab.id"
        @update:open="updateTabMenu(entry.tab.id, $event)"
      >
        <ContextMenuTrigger as-child @contextmenu="openTabMenu($event, entry.tab.id)">
          <div
            class="tab"
            :class="{
              active: entry.active,
              preview: entry.tab.preview,
              fixed: entry.fixed,
              'pin-end': entry.pinEnd,
              lifted: entry.lifted,
              settling: entry.settling,
            }"
            :style="entry.style"
            :title="entry.title"
            @pointerdown="onTabDown($event, entry.tab.id)"
            @dblclick="onTabDbl(entry, $event)"
            @mouseenter="hovered = entry.tab.id"
            @mouseleave="hovered = ''"
            @auxclick="($event.button === 1) && closeTab(entry.tab.id)"
          >
            <span v-if="entry.pill" class="tab-pill"></span>
            <span v-if="entry.showIcon" class="tab-kind-slot">
              <Icon v-if="entry.icon" :name="entry.icon" :size="14" class="tab-kind" />
              <span v-if="entry.method" class="tab-method cap-line" :class="methodInkClass(entry.method)">
                {{ entry.method }}
              </span>
            </span>
            <input
              v-if="renaming?.id === entry.tab.id"
              :ref="setRenameInput"
              v-model="renameDraft"
              class="tab-rename"
              spellcheck="false"
              @pointerdown.stop
              @click.stop
              @keydown.enter.prevent="commitRename()"
              @keydown.esc="cancelRename()"
              @blur="commitRename()"
            />
            <span v-else-if="entry.showTitle" class="tab-title cap-line">{{ entry.title }}</span>
            <button
              v-if="entry.showDot"
              class="tab-slot"
              :title="t('tabs.unsavedClose')"
              @pointerdown.stop
              @click.stop="closeTab(entry.tab.id)"
            >
              <span class="tab-dot"></span>
            </button>
            <button
              v-else-if="entry.showX"
              class="tab-slot"
              :title="closeHint"
              @pointerdown.stop
              @click.stop="closeTab(entry.tab.id)"
            >
              <Icon name="X" :size="12" :stroke-width="2.8" />
            </button>
          </div>
        </ContextMenuTrigger>

        <ContextMenuContent class="tab-menu" :reference="menuAnchor" side="bottom" align="start" :side-offset="6">
          <ContextMenuItem v-if="entry.tab.preview" icon="Bookmark" @select="tabs.keep(entry.tab.id)">
            {{ t('tabs.keep') }}
          </ContextMenuItem>
          <ContextMenuItem icon="Pin" @select="tabs.pin(entry.tab.id, !entry.tab.pinned)">
            {{ entry.tab.pinned ? t('tabs.unpin') : t('tabs.pin') }}
          </ContextMenuItem>
          <ContextMenuItem v-if="entry.tab.kind === TabKind.TabKindRequest" icon="Copy" @select="tabs.duplicate(entry.tab.id)">
            {{ t('tabs.duplicate') }}
          </ContextMenuItem>
          <ContextMenuItem v-if="entry.node" icon="Pencil" @select="startRename(entry)">
            {{ t('tabs.rename') }}
          </ContextMenuItem>
          <ContextMenuItem
            v-if="entry.tab.kind === TabKind.TabKindRequest && entry.draft?.url"
            icon="Download"
            :shortcut="hint('save')"
            @select="saveToCollection(entry.tab.id)"
          >
            {{ t('tabs.saveToCollection') }}
          </ContextMenuItem>
          <ContextMenuItem
            v-if="entry.tab.record || entry.tab.ref"
            :icon="entry.tab.record ? 'Clock' : 'PanelLeft'"
            @select="reveal(entry)"
          >
            {{ entry.tab.record ? t('tabs.showInHistory') : t('tabs.revealInSide') }}
          </ContextMenuItem>
          <ContextMenuSeparator />
          <ContextMenuItem icon="X" :shortcut="hint('closeTab')" @select="tabs.close(entry.tab.id)">
            {{ t('tabs.closeTab') }}
          </ContextMenuItem>
          <ContextMenuItem icon="X" :shortcut="hint('closeOthers')" @select="tabs.closeOthers(entry.tab.id)">
            {{ t('tabs.closeOthers') }}
          </ContextMenuItem>
          <ContextMenuItem icon="X" @select="tabs.closeRight(entry.tab.id)">
            {{ t('tabs.closeRight') }}
          </ContextMenuItem>
        </ContextMenuContent>
      </ContextMenu>
    </div>
    <AppTabSwitcher :entries="switcherEntries" :hidden-count="hiddenCount" />
    <button class="tab-new" :title="hint('newTab')" @click="openTab">
      <Icon name="Plus" :size="14" />
    </button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.tab-strip {
  @apply flex-1 min-w-0 flex items-center;
  padding-left: 0.3125rem;
}

.tab-scroll {
  @apply flex items-center;
  gap: 0.125rem;
  flex: 0 1 auto;
  min-width: 0;
  height: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: none;
  padding: 0 0.5625rem;
  margin: 0 -0.5625rem;
}

.tab-scroll::-webkit-scrollbar {
  display: none;
}

.tab {
  @apply relative flex items-center flex-none cursor-default;
  z-index: 1;
  height: 1.875rem;
  gap: 0.4375rem;
  padding: 0 6px 0 10px;
  border-radius: 0.4375rem;
  color: var(--text-secondary);
  font-size: var(--text-13);
  user-select: none;
  transition: transform 0.2s cubic-bezier(.2, .8, .2, 1);
  --wails-draggable: no-drag;
}

.tab.fixed,
.tiny .tab {
  justify-content: center;
  padding: 0;
}

.tab.fixed {
  width: 32px;
  transition: none;
}

.no-anim .tab {
  transition: none;
}

.tab:hover {
  color: var(--text);
}

.tab.active {
  background: var(--bg);
  color: var(--text);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.12), 0 0 0 1px var(--border);
}

.tab.lifted {
  z-index: 5;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.16);
  transition: none;
}

.tab.settling {
  z-index: 5;
}

.tab.preview .tab-title {
  font-style: italic;
}

.tab.pin-end {
  margin-right: 1.1875rem;
}

.tab.pin-end::after {
  content: '';
  position: absolute;
  right: -0.625rem;
  top: 50%;
  width: 1px;
  height: 1rem;
  margin-top: -0.5rem;
  background: var(--border);
  pointer-events: none;
}

.tab-pill {
  position: absolute;
  left: 0;
  right: 0;
  top: 0;
  bottom: 0;
  border-radius: 0.5rem;
  background: var(--bg-hover);
  box-shadow:
    inset 0 0 0 1px var(--border),
    0 1px 2px rgba(0, 0, 0, 0.06);
  z-index: -1;
  pointer-events: none;
}

.tab-kind-slot {
  @apply flex items-center;
  flex: 0 1 auto;
  gap: 0.4375rem;
  min-width: 0;
  padding-block: 0.5rem;
  margin-block: -0.5rem;
  overflow: hidden;
}

.tab-kind {
  @apply flex-none;
}

.tab.active .tab-kind {
  color: var(--accent);
}

.tab:not(.active) .tab-kind {
  color: var(--text-tertiary);
}

.tab-method {
  @apply flex-none;
  font-family: var(--mono);
  font-size: var(--text-12);
  font-weight: 600;
}

.tab-title {
  @apply flex-1 min-w-0;
  overflow: hidden;
  white-space: nowrap;
  -webkit-mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent);
  mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent);
}

.tab-rename {
  @apply flex-1 min-w-0;
  height: 1.375rem;
  border-radius: 0.25rem;
  border: 1px solid var(--accent);
  background: var(--bg-panel);
  color: var(--text);
  font-size: var(--text-13);
  padding: 0 0.25rem;
  outline: none;
}

.tab-slot {
  @apply flex-none flex items-center justify-center;
  width: 1.25rem;
  height: 1.25rem;
  margin-left: auto;
  padding: 0;
  border: 0;
  border-radius: 999px;
  background: transparent;
  color: var(--text-tertiary);
  cursor: default;
}

.tab-slot:hover {
  background: var(--bg-hover);
  color: var(--text);
}

.tab-dot {
  width: 0.4375rem;
  height: 0.4375rem;
  border-radius: 999px;
  background: var(--text-tertiary);
}

.tab-new {
  @apply flex items-center justify-center flex-none;
  align-self: center;
  width: 1.75rem;
  height: 1.75rem;
  margin: 0 0 0 0.3125rem;
  border: 0;
  border-radius: 0.4375rem;
  background: transparent;
  color: var(--text-secondary);
  cursor: default;
  --wails-draggable: no-drag;
}

.tab-new:hover {
  background: var(--bg-hover);
  color: var(--text);
}
</style>
