<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef } from 'vue'
import { TabKind } from '../../../bindings/schemo/internal/domain'
import { useTabsStore } from '../../stores/tabs'
import { useRecordsStore } from '../../stores/records'
import { useCollectionsStore } from '../../stores/collections'
import { contentOf, nodeOf } from '../../stores/content'
import { methodInkClass } from '../../lib/format'
import { tabView } from '../../lib/tabView'
import { findCollection } from '../../lib/collectionTree'
import { useCommands } from '../../composables/useCommands'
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
import { isComposing } from '../../lib/keys'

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
// What each tab shows, apart from the views below: the row sizes tabs by it, and the views read the row.
const described = computed(() =>
  ordered.value.map((tab) => {
    const instance = contentOf(tab.id)
    const draft =
      instance && instance.kind === TabKind.TabKindRequest
        ? { method: instance.draft.method.value, url: instance.draft.url.value, protocol: instance.draft.protocol.value }
        : null
    // A tab that was never shown has no draft yet; its record or kind stands in.
    const view = tabView(tab, { tree: collections.tree, records: records.records, draft })
    return { tab, instance, draft, view }
  })
)

const stripEl = useTemplateRef<HTMLElement>('stripEl')
const row = useTabRow({
  tabs: () =>
    described.value.map(({ tab, view }) => ({
      id: tab.id,
      compact: isCompactTab(tab),
      title: view.title,
      method: view.method,
    })),
  activeId: () => tabs.activeId,
  strip: stripEl,
  move: (id, onto) => tabs.move(id, onto),
})
const { visibleIds, hiddenCount, carried, settling, noAnim } = row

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

const allViews = computed(() =>
  described.value.map(({ tab, instance, draft, view }, position) => {
    const node = nodeOf(tab.id)
    const active = tab.id === tabs.activeId
    const carrying = !!carried.value
    const over = hovered.value === tab.id && !carrying
    const dirty = instance?.kind === TabKind.TabKindRequest && instance.dirty.value
    const fixed = isCompactTab(tab)
    const slot = fixed ? undefined : row.slotOf(tab.id)
    const tiny = !!slot?.tiny
    const closeOk = !carrying && !tab.pinned && (active || (over && !slot?.compact))
    const off = slot ? row.offsetOf(tab.id) : 0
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
      tiny,
      cut: !!slot?.cut,
      showIcon: fixed || !(tiny && active),
      showTitle: !fixed && !tiny,
      showX: !fixed && closeOk && !(dirty && !over),
      showDot: !fixed && dirty && !(over && closeOk) && !(tiny && !active),
      lifted: carried.value === tab.id && settling.value !== tab.id,
      settling: settling.value === tab.id,
      style: slot ? { width: `${slot.width}px`, transform: off ? `translateX(${off}px)` : undefined } : undefined,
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
function tabElementId(id: string): string {
  return `strip-tab-${id}`
}

// The strip is a tablist: the active tab takes Tab, the arrows and Home and End walk the tabs and
// open them, Delete closes one. The close buttons stay out of the Tab order, as Delete covers them.
async function onTabKey(event: KeyboardEvent, id: string) {
  const ids = views.value.map((entry) => entry.tab.id)
  const at = ids.indexOf(id)
  const step: Record<string, number> = { ArrowLeft: at - 1, ArrowRight: at + 1, Home: 0, End: ids.length - 1 }
  if (event.key in step) {
    event.preventDefault()
    const next = ids[Math.min(ids.length - 1, Math.max(0, step[event.key]))]
    if (!next) return
    await tabs.activate(next)
    await nextTick()
    document.getElementById(tabElementId(next))?.focus()
  } else if (event.key === 'Delete') {
    event.preventDefault()
    await closeTab(id)
  }
}

function onTabDown(event: PointerEvent, id: string) {
  if (event.button !== 0 || event.ctrlKey) return
  void tabs.activate(id)
  row.press(event, id)
}

// A tab closed under a pointer that has not moved off it hands its room and the hover to the tab in
// its place, so the next close button is right there; widths hold until the pointer leaves.
async function closeTab(id: string) {
  const hold = row.freeze(id)
  await tabs.close(id)
  if (hold && hovered.value === id && !tabs.tabs.some((tab) => tab.id === id)) hovered.value = hold()
}

function openTab() {
  row.release()
  void tabs.newTab()
}

function leaveStrip() {
  if (!carried.value) row.release()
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
  <div ref="stripEl" class="tab-strip" :class="{ 'no-anim': noAnim }" @mouseleave="leaveStrip">
    <div class="tab-scroll" role="tablist" :aria-label="t('tabs.label')">
      <ContextMenu
        v-for="entry in views"
        :key="entry.tab.id"
        :open="menuId === entry.tab.id"
        @update:open="updateTabMenu(entry.tab.id, $event)"
      >
        <ContextMenuTrigger as-child @contextmenu="openTabMenu($event, entry.tab.id)">
          <div
            :id="tabElementId(entry.tab.id)"
            class="tab"
            role="tab"
            :aria-selected="entry.active"
            :tabindex="entry.active ? 0 : -1"
            :class="{
              active: entry.active,
              preview: entry.tab.preview,
              fixed: entry.fixed,
              'pin-end': entry.pinEnd,
              tiny: entry.tiny,
              cut: entry.cut,
              lifted: entry.lifted,
              settling: entry.settling,
            }"
            :style="entry.style"
            :title="entry.title"
            :aria-label="entry.dirty ? t('tabs.unsavedName', { name: entry.title }) : undefined"
            @pointerdown="onTabDown($event, entry.tab.id)"
            @keydown="onTabKey($event, entry.tab.id)"
            @dblclick="onTabDbl(entry, $event)"
            @mouseenter="hovered = entry.tab.id"
            @mouseleave="hovered = ''"
            @auxclick="($event.button === 1) && closeTab(entry.tab.id)"
          >
            <span v-if="entry.pill" class="tab-pill"></span>
            <span v-if="entry.showIcon" class="tab-kind-slot">
              <Icon v-if="entry.icon" :name="entry.icon" :size="16" class="tab-kind" />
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
              autocorrect="off"
              autocapitalize="off"
              @pointerdown.stop
              @click.stop
              @keydown.enter.prevent="!isComposing($event) && commitRename()"
              @keydown.esc="cancelRename()"
              @blur="commitRename()"
            />
            <span v-else-if="entry.showTitle" class="tab-title cap-line">{{ entry.title }}</span>
            <!-- The pointer's way to close, so not a control of its own inside the tab: a tab is
                 closed from the keyboard with Delete, and its unsaved state is in its name. -->
            <span
              v-if="entry.showDot"
              aria-hidden="true"
              class="tab-slot"
              :title="t('tabs.unsavedClose')"
              @pointerdown.stop
              @click.stop="closeTab(entry.tab.id)"
            >
              <span class="tab-dot"></span>
            </span>
            <span
              v-else-if="entry.showX"
              aria-hidden="true"
              class="tab-slot"
              :title="closeHint"
              @pointerdown.stop
              @click.stop="closeTab(entry.tab.id)"
            >
              <Icon name="X" :size="12" />
            </span>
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
    <button type="button" class="tab-new" :title="hint('newTab')" :aria-label="t('tabs.empty.newTab')" @click="openTab">
      <Icon name="Plus" :size="14" />
    </button>
  </div>
</template>

<style scoped>
@reference "../../style.css";

.tab-strip {
  @apply flex-1 min-w-0 flex items-center;
  padding-inline-start: 0.3125rem;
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
  transition:
    transform 0.2s cubic-bezier(.2, .8, .2, 1),
    width 0.2s cubic-bezier(.2, .8, .2, 1);
  --wails-draggable: no-drag;
}

.tab.fixed,
.tab.tiny {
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
  margin-inline-end: 1.1875rem;
}

.tab.pin-end::after {
  content: '';
  position: absolute;
  inset-inline-end: -0.625rem;
  top: 50%;
  width: 1px;
  height: 1rem;
  margin-top: -0.5rem;
  background: var(--border);
  pointer-events: none;
}

.tab-pill {
  position: absolute;
  inset-inline-start: 0;
  inset-inline-end: 0;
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
  font-weight: 550;
}

.tab-title {
  @apply flex-1 min-w-0;
  overflow: hidden;
  white-space: nowrap;
}

.tab.cut .tab-title {
  -webkit-mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent);
  mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent);
}

.tab-rename {
  @apply flex-1 min-w-0;
  height: 1.375rem;
  border-radius: 0.375rem;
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
  margin-inline-start: auto;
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
