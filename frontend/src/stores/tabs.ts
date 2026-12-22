import { defineStore } from 'pinia'
import { computed, nextTick, onScopeDispose, ref, watch } from 'vue'
import { TabKind, type Collection, type Draft, type DraftID, type Tab } from '../../bindings/schemo/internal/domain'
import { Workspaces } from '../../bindings/schemo/internal/workspace'
import { Drafts } from '../../bindings/schemo/internal/request'
import { callOrToast, runOrToast } from '../lib/calls'
import { focusUrlField } from '../lib/intents'
import { markStep } from '../composables/useGettingStarted'
import { useSettings } from '../composables/useSettings'
import { useToast } from '../composables/useToast'
import { t } from '../i18n'
import { useEnvironmentsStore } from './environments'
import * as strip from '../lib/strip'
import type { RequestSource } from '../lib/requestSource'
import {
  askUnsaved,
  contentOf,
  dropContent,
  ensureContent,
  keepOnly,
  markBornEmpty,
  paneSource,
  requestOf,
  warmContent,
  type AnyInstance,
} from './content'

/** A tab that was closed and the place it stood at. */
interface ClosedTab {
  tab: Tab
  at: number
}

// How many closed tabs a workspace remembers.
const CLOSED_KEPT = 20

/** The strip: what is open, in what order, and which tab the work area shows. The window owns its
 *  rules (lib/strip); Go keeps the strip of each workspace and the drafts its request tabs edit. */
export const useTabsStore = defineStore('tabs', () => {
  const state = ref<strip.StripState>({ tabs: [], active: '' })
  const tabs = computed(() => state.value.tabs)
  const activeId = computed(() => state.value.active)

  // The workspace the strip on screen belongs to; empty until it is read and after a reset.
  let workspace = ''
  // Bumped by a reset, so work that awaited across a workspace switch does not land in the next one.
  let generation = 0
  // The last tree the collections reported: a strip read after it is checked against it.
  let tree: Collection[] | null = null
  // The workspaces whose strip this run has read. "Restore tabs" off starts each one fresh once.
  const seen = new Set<string>()
  // The tabs closed lately in each workspace, the last one last. A new request's draft outlives its
  // tab while it is listed here; what is left at exit is cleared by Go at the next start.
  const closedIn = new Map<string, ClosedTab[]>()
  const closed = ref<ClosedTab[]>([])
  const canReopen = computed(() => closed.value.length > 0)
  // Saves and draft deletions go out one after another, so the last strip written is the last one made.
  let writes: Promise<unknown> = Promise.resolve()

  const activeTab = computed(() => tabs.value.find((tab) => tab.id === activeId.value) ?? null)
  const activeKind = computed<TabKind | null>(() => activeTab.value?.kind ?? null)
  const activeInstance = computed<AnyInstance | null>(() =>
    activeId.value ? contentOf(activeId.value) : null
  )

  /** The pane's view of the active tab, for a request: a page draws the window's own stores. */
  const pane = computed<RequestSource | null>(() => {
    const instance = activeInstance.value
    if (!instance || instance.kind !== TabKind.TabKindRequest) return null
    return paneSource(instance)
  })

  // The preview resolves variables, so another environment, or an edit to one, redraws it.
  watch(
    () => useEnvironmentsStore().envState,
    () => {
      const instance = activeInstance.value
      if (instance?.kind === TabKind.TabKindRequest) void instance.draft.refreshPreview()
    }
  )

  function apply(change: strip.Change, beforeContent?: () => void) {
    const unchanged = change.tabs === state.value.tabs && change.active === state.value.active
    state.value = { tabs: change.tabs, active: change.active }
    beforeContent?.()
    keepOnly(tabs.value.map((tab) => tab.id))
    for (const tab of tabs.value) void warmContent(tab)
    const shown = activeTab.value
    if (shown) void ensureContent(shown)
    if (!workspace || (unchanged && change.dropped.length === 0)) return
    const saved = { workspace, tabs: change.tabs, active: change.active }
    writes = writes
      .then(() => runOrToast(Workspaces.SaveTabs(saved), 'errors.tabsFailed'))
      .then(() => Promise.all(change.dropped.map((id) => Drafts.Discard(saved.workspace, id).catch(() => {}))))
  }

  async function load() {
    const at = generation
    const read = await callOrToast(Workspaces.Tabs(), 'errors.tabsFailed')
    if (!read || at !== generation) return
    workspace = read.workspace
    let change = strip.restored(read.tabs ?? [], read.active)
    if (!seen.has(workspace)) {
      seen.add(workspace)
      if (useSettings().settings.value?.restoreTabs === false) {
        const left = change.tabs.map((tab) => tab.draftId).filter(strip.isTabDraft) as DraftID[]
        change = { ...strip.restored([], ''), dropped: [...change.dropped, ...left] }
      }
    }
    if (tree) {
      const checked = strip.reconcile(change, tree)
      change = { ...checked, dropped: [...change.dropped, ...checked.dropped] }
    }
    closed.value = closedIn.get(workspace) ?? []
    apply(change)
  }

  /** Closes the tabs of collections and requests that are no longer in the tree. One with unsaved
   *  edits stays as a new request, unless it was removed in this window: that was confirmed here. */
  function reconcile(next: Collection[], removedHere: ReadonlySet<string> = new Set()) {
    tree = next
    if (!workspace) return
    const gone = strip.goneFrom(next)
    for (const tab of tabs.value.filter((tab) => gone(tab) && !removedHere.has(tab.ref!))) {
      const request = requestOf(tab.id)
      if (!request?.unsaved.value) continue
      const name = request.node.value?.name || t('collections.unnamedRequest')
      const draftId = strip.mintDraftId()
      apply(strip.detach(state.value, tab.id, draftId), () => request.detach(draftId))
      useToast().show(t('tabs.keptAfterDelete', { name }), 'error')
    }
    const change = strip.reconcile(state.value, next)
    if (change.tabs !== state.value.tabs) apply(change)
  }

  /** Opens the thing named, or shows its tab when it is already open. */
  async function open(input: strip.OpenInput) {
    const at = generation
    const already = strip.indexOfSameThing(tabs.value, input) >= 0
    // A plain open lands in the preview slot, so the preview there now steps aside — and a dirty
    // collection card leaves only after its own dialog.
    if (!input.newTab && input.ref && !already) {
      const preview = tabs.value.find((tab) => tab.preview)
      if (preview && !(await askUnsaved(preview.id))) return
    }
    let draftId = input.draftId
    if (input.kind === TabKind.TabKindRequest && input.record && !draftId && !already) {
      // A record opens as a request laid out from it: the draft is written before the tab exists.
      draftId = strip.mintDraftId()
      if (!(await runOrToast(Drafts.FromRecord(draftId, input.record), 'errors.tabsFailed'))) return
    }
    if (at !== generation) return
    apply(strip.open(state.value, { ...input, draftId }))
  }

  /** A blank request tab at the end — the strip's "+". */
  function newTab() {
    const change = strip.append(state.value)
    apply(change, () => markBornEmpty(change.active))
    void nextTick(() => {
      if (activeId.value === change.active) focusUrlField()
    })
  }

  /** Opens the overview page — one of it, as with the history. */
  async function openWelcome(background = false) {
    await open({ kind: TabKind.TabKindWelcome, background })
  }

  /** Opens the history page — the strip keeps one, wherever it was opened from. */
  async function openHistory(background = false) {
    await open({ kind: TabKind.TabKindHistory, background })
  }

  /** Opens the capture page — one of it, as with the history. */
  async function openCapture(background = false) {
    markStep('capture')
    await open({ kind: TabKind.TabKindCapture, background })
  }

  /** Opens the pages this workspace has published — one of it, as with the history. */
  async function openPublications(background = false) {
    await open({ kind: TabKind.TabKindPubs, background })
  }

  /** Opens a collection's page. */
  async function openCollection(id: string, keep = false, background = false) {
    await open({ kind: TabKind.TabKindCollections, ref: id, newTab: keep, background })
  }

  /** Opens a saved request to edit, with the edits left in it; a plain click is a preview. */
  async function openNode(id: string, keep = false, background = false) {
    await open({ kind: TabKind.TabKindRequest, ref: id, draftId: id as DraftID, newTab: keep, background })
  }

  async function openNodeWithUrl(id: string, url: string) {
    await openNode(id, true)
    const tab = activeTab.value
    if (tab?.ref !== id || tab.kind !== TabKind.TabKindRequest) return
    const instance = await warmContent(tab)
    if (activeId.value !== tab.id || instance.kind !== TabKind.TabKindRequest || instance.node.value?.id !== id) return
    instance.draft.setUrl(url)
  }

  /** Opens a history record — sent by hand or captured: both are requests laid out from it. */
  async function openRecord(id: string, keep = false, background = false) {
    await open({ kind: TabKind.TabKindRequest, record: id, newTab: keep, background })
  }

  /** Opens an independent editable copy of a history request. */
  async function editRecord(id: string) {
    const at = generation
    const draftId = strip.mintDraftId()
    if (!(await runOrToast(Drafts.FromRecord(draftId, id), 'errors.tabsFailed')) || at !== generation) return
    apply(strip.open(state.value, { kind: TabKind.TabKindRequest, draftId, newTab: true }))
  }

  // How many times a tab has been turned to. The same tab clicked again is still a turn to it —
  // the work area may be showing a section's own page, and this is how it steps aside.
  const activationTick = ref(0)

  function activate(id: string) {
    activationTick.value++
    apply(strip.activate(state.value, id))
  }

  // What leaving a set of tabs takes: a bound request with unsaved edits answers first — and a "no"
  // leaves every tab where it is — and a keystroke still owed is written home before its tab is gone.
  async function closeTabs(ids: string[], change: () => strip.Change) {
    const at = generation
    for (const id of ids) {
      if (!(await askUnsaved(id)) || at !== generation) return
    }
    for (const id of ids) {
      const request = requestOf(id)
      if (request && (!(await request.draft.flush()) || at !== generation)) return
    }
    apply(remembering(change()))
  }

  // Remembers the tabs a change closes, for them to be reopened. Their drafts are kept with them, and
  // the ones of tabs pushed out of the list go instead.
  function remembering(change: strip.Change): strip.Change {
    const left = new Set(change.tabs.map((tab) => tab.id))
    const gone = tabs.value
      .map((tab, at) => ({ tab, at }))
      .filter(({ tab }) => !left.has(tab.id) && !isEmpty(tab))
    if (gone.length === 0) return change
    // The first of several closed at once comes back first, so each finds its place again.
    const listed = [...closed.value, ...gone.toReversed()]
    const forgotten = listed.splice(0, Math.max(0, listed.length - CLOSED_KEPT))
    keepClosed(listed)
    const kept = new Set(gone.map(({ tab }) => tab.draftId))
    return {
      ...change,
      dropped: [...change.dropped.filter((id) => !kept.has(id)), ...draftsOfClosed(forgotten)],
    }
  }

  function keepClosed(list: ClosedTab[]) {
    closed.value = list
    closedIn.set(workspace, list)
  }

  const draftsOfClosed = (list: ClosedTab[]) =>
    list.map(({ tab }) => tab.draftId).filter(strip.isTabDraft) as DraftID[]

  // A new request nothing was put in is no loss, and there is nothing to bring back.
  function isEmpty(tab: Tab): boolean {
    const request = requestOf(tab.id)
    return !!request && !request.node.value && !request.unsaved.value && !request.draft.url.value
  }

  /** Brings back the tab closed last, with the draft it had. One that is open again, or whose request
   *  is gone, is passed over for the one closed before it. */
  function reopenClosed() {
    const passed: ClosedTab[] = []
    const list = [...closed.value]
    const gone = tree ? strip.goneFrom(tree) : () => false
    while (list.length > 0) {
      const last = list.pop()!
      if (gone(last.tab) || strip.indexOfSameTab(tabs.value, last.tab) >= 0) {
        passed.push(last)
        continue
      }
      keepClosed(list)
      const change = strip.reopen(state.value, last.tab, last.at)
      apply({ ...change, dropped: draftsOfClosed(passed) })
      return
    }
    keepClosed(list)
    if (passed.length > 0) apply({ ...state.value, dropped: draftsOfClosed(passed) })
  }

  async function close(id: string) {
    if (!tabs.value.some((tab) => tab.id === id)) return
    await closeTabs([id], () => strip.closeOne(state.value, id))
  }

  async function closeOthers(id: string) {
    if (!tabs.value.some((tab) => tab.id === id)) return
    const closing = tabs.value.filter((tab) => tab.id !== id && !tab.pinned).map((closed) => closed.id)
    await closeTabs(closing, () => strip.closeOthers(state.value, id))
  }

  async function closeRight(id: string) {
    const at = tabs.value.findIndex((tab) => tab.id === id)
    if (at < 0) return
    const closing = tabs.value.slice(at + 1).filter((one) => !one.pinned).map((closed) => closed.id)
    await closeTabs(closing, () => strip.closeRight(state.value, id))
  }

  function pin(id: string, pinned: boolean) {
    apply(strip.pin(state.value, id, pinned))
  }

  function keep(id: string) {
    apply(strip.keep(state.value, id))
  }

  function move(id: string, to: string) {
    apply(strip.move(state.value, id, to))
  }

  /** Copies a request tab right after itself, onto a copy of its draft. */
  async function duplicate(id: string) {
    const at = generation
    const source = tabs.value.find((tab) => tab.id === id)
    if (!source?.draftId || strip.isPage(source.kind)) return
    const request = requestOf(id)
    if (request && !(await request.draft.flush())) return
    const draftId = strip.mintDraftId()
    if (!(await runOrToast(Drafts.Copy(source.draftId, draftId), 'errors.tabsFailed')) || at !== generation) return
    apply(strip.duplicate(state.value, id, draftId))
  }

  /** A request tab is pointed at the node its draft has just been saved as. `sent` is the draft as it
   *  was saved: what was typed since is unsaved. The answer and a running exchange stay in the tab. */
  async function adoptNode(id: string, nodeId: string, sent: Draft) {
    const at = generation
    const request = requestOf(id)
    // A write still owed to the draft being left would bring it back after it is discarded.
    if (request) await request.draft.flush()
    const opened = request && await callOrToast(Drafts.Open(nodeId as DraftID), 'collections.readFailed')
    if (at !== generation || !tabs.value.some((tab) => tab.id === id)) return
    apply(strip.adopt(state.value, id, nodeId), () => {
      if (opened && requestOf(id) === request) request!.adopt(opened, sent)
      else dropContent(id)
    })
  }

  /** What a workspace switch leaves behind: the strip belongs to the workspace being left. */
  function reset() {
    generation++
    workspace = ''
    tree = null
    closed.value = []
    state.value = { tabs: [], active: '' }
    keepOnly([])
  }

  onScopeDispose(reset)

  return {
    tabs,
    activeId,
    activeTab,
    activeKind,
    activeInstance,
    pane,
    activationTick,
    load,
    reconcile,
    open,
    newTab,
    openWelcome,
    openHistory,
    openCapture,
    openPublications,
    openCollection,
    openNode,
    openNodeWithUrl,
    openRecord,
    editRecord,
    activate,
    close,
    closeOthers,
    closeRight,
    canReopen,
    reopenClosed,
    pin,
    keep,
    move,
    duplicate,
    adoptNode,
    reset,
  }
})
