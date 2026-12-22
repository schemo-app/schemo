import { defineStore } from 'pinia'
import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { useWorkspaceSnapshot } from '../composables/useWorkspaceSnapshot'
import { useChangedEvent } from '../composables/useWailsEvent'
import { findCollection, holderOf, trailOf, walkTree } from '../lib/collectionTree'
import { t } from '../i18n'
import {
  TabKind,
  type Auth,
  type Collection,
  type CollectionRun,
  type CollectionRunResult,
  type Draft,
  type DraftID,
} from '../../bindings/schemo/internal/domain'
import { Collections, type CollectionPatch } from '../../bindings/schemo/internal/workspace'
import { Drafts, Runs, type RunProgress } from '../../bindings/schemo/internal/request'
import { callOrToast, runOrToast } from '../lib/calls'
import { markStep } from '../composables/useGettingStarted'
import { useTabsStore } from './tabs'
import { useWorkspacesStore } from './workspaces'
import {
  draftById,
  recordInto,
  refreshRequests,
} from './content'

/** Which of a collection's page's sections is on screen. The page owns the choice and the tree asks
 *  for one, so the words live here where both can name them. */
export type CollectionSection = 'overview' | 'docs' | 'auth' | 'vars' | 'scripts' | 'runs'

/** The tree and the runs; a request card lives in the tab it belongs to (stores/content). */
export const useCollectionsStore = defineStore('collections', () => {
  const tabs = useTabsStore()
  const workspaces = useWorkspacesStore()

  const snapshot = useWorkspaceSnapshot<Collection[]>([])
  const tree = snapshot.state

  const expanded = ref<{ [id: string]: boolean }>({})
  const filter = ref('')
  // Where the next ⌘S puts the next request: the save sheet promises it in as many words.
  const lastSaveTarget = ref('')
  // A collection made by a button has no row to type its name in yet; the tree opens one as soon as
  // the row exists. `pendingCreate` is the same from the other side: the level a new request goes in.
  const pendingRename = ref<string | null>(null)
  const pendingCreate = ref<string | null>(null)
  // The same from the other side again: the row a key or a menu asked to remove, and the section of
  // the page a menu asked to open — the page holds its section itself, so it answers when told.
  const pendingRemove = ref<string | null>(null)
  const pendingSection = ref<CollectionSection | null>(null)
  // The environment the Variables section filters by when it opens; '' shows every set.
  const varsFilter = ref('')

  // The strip drives the tree highlight, never the other way round.
  const collectionTabId = computed<string | null>(() =>
    tabs.activeKind === TabKind.TabKindCollections ? tabs.activeTab?.ref || null : null
  )
  const selectedId = computed<string | null>(() =>
    tabs.activeKind === TabKind.TabKindCollections ? collectionTabId.value : tabs.activeTab?.ref || null
  )

  const trail = computed(() => trailOf(tree.value, selectedId.value))
  const selected = computed(() => trail.value?.node ?? null)
  const collectionId = computed(
    () => collectionTabId.value ?? holderOf(trail.value)?.id ?? null
  )
  // Whether the work area is in the collections at all — the tree's own keys ask.
  const inCollections = computed(
    () => tabs.activeKind === TabKind.TabKindCollections || selectedId.value !== null
  )
  // The level a new row would join: a folder's row names the folder, a request's names its collection.
  const selectedLevel = computed(() => (selected.value ? collectionId.value : selectedId.value) ?? '')
  // What the open level is called: the status bar names it, or the path to a card inside it.
  const levelName = computed(() => trail.value?.node?.name ?? trail.value?.collection?.name ?? '')
  // A collection runs everything inside it and answers with the empty id; a request is itself.
  const runNodeId = computed(() => selected.value?.id ?? '')

  // The tree is Go's: it is read whole after every change, ours or anyone's, and the strip closes
  // the tabs whose content was removed.
  async function load() {
    const signal = snapshot.signal()
    const loaded = await callOrToast(
      snapshot.take(Collections.Tree(), (tree) => tree ?? []),
      'collections.readFailed'
    )
    if (loaded !== undefined && !signal.aborted) tabs.reconcile(tree.value, removedHere)
  }

  // A write answers with nothing but what it made; the tree is read again once Go has it.
  async function write<T>(call: Promise<T>): Promise<T | undefined> {
    const signal = snapshot.signal()
    const made = await callOrToast(call, 'collections.saveFailed')
    if (made === undefined || signal.aborted) return undefined
    await load()
    return signal.aborted ? undefined : made
  }

  // A write that answers nothing: `write` would read its void answer as a refusal.
  async function change(call: Promise<unknown>): Promise<boolean> {
    const signal = snapshot.signal()
    const done = await runOrToast(call, 'collections.saveFailed')
    if (done && !signal.aborted) await load()
    return done
  }

  // Another window, an agent, sync or an import changed the tree: it is read again, and so are the
  // requests open in tabs.
  useChangedEvent(['collection', 'request'], async () => {
    await load()
    await refreshRequests()
  }, () => workspaces.activeId)

  // What a workspace switch leaves behind: everything that names something of the workspace being left.
  function reset() {
    snapshot.reset()
    lastRuns.value = {}
    expanded.value = {}
    running.value = null
    filter.value = ''
    lastSaveTarget.value = ''
    pendingRename.value = null
    pendingCreate.value = null
    pendingRemove.value = null
    pendingSection.value = null
  }

  // A folder is a collection with a parent; empty is the top of the tree, where the panel's "+" puts it.
  async function createCollection(name: string, parentId = '') {
    const signal = snapshot.signal()
    const created = await write(Collections.CreateCollection(name, '', parentId))
    if (!created || signal.aborted) return
    // The new row comes back by id, so the selection and the rename box land on it.
    await select(created.id)
    if (!signal.aborted) pendingRename.value = created.id
  }

  async function createNode(collection: string, name: string, method = 'GET'): Promise<boolean> {
    const signal = snapshot.signal()
    const created = await write(Collections.CreateNode(collection, name, method))
    if (!created || signal.aborted) return false
    expanded.value[collection] = true
    // A new request opens straight away: it was made to be filled in.
    await select(created.id)
    return true
  }

  // A collection or request dropped somewhere; an empty parent is the top level.
  const move = (id: string, parentId: string, position: number) =>
    change(Collections.Move(id, parentId, position))
  const update = (id: string, patch: CollectionPatch) => change(Collections.Update(id, patch))
  const rename = (id: string, name: string) => update(id, { name })
  const setDescription = (id: string, description: string) => update(id, { description })
  // The level's own auth, which everything inside inherits; "None" is an empty auth.
  const saveAuth = (id: string, auth: Auth) => update(id, { auth })
  const duplicate = (id: string) =>
    change(Collections.Duplicate(id, t('collections.copySuffix')))

  // What was removed in this window, each after a question of its own.
  const removedHere = new Set<string>()

  async function remove(id: string): Promise<boolean> {
    const collection = findCollection(tree.value, id)
    const going = [id, ...[...walkTree(collection ? [collection] : [])].flatMap(({ collection }) =>
      [collection.id, ...(collection.items ?? []).map((node) => node.id)]
    )]
    for (const gone of going) removedHere.add(gone)
    const done = await change(Collections.Delete(id))
    if (!done) for (const kept of going) removedHere.delete(kept)
    return done
  }

  // Saving a request tab makes the tab the node's own: it stays where it was, pin and position
  // kept, and what stands under it becomes the card of the collection it was just saved to.
  async function bindTabToNode(nodeId: string, sent: Draft) {
    markStep('save')
    const tab = tabs.tabs.find((tab) => tab.kind === TabKind.TabKindRequest && tab.draftId === sent.id)
    if (tab) await tabs.adoptNode(tab.id, nodeId, sent)
  }

  // Saving copies the named draft into a collection; the draft is not touched. Answers whether it
  // landed: the sheet has two things to do after it, neither right on a refusal.
  async function saveDraft(collection: string, name: string, draftID: DraftID): Promise<boolean> {
    const signal = snapshot.signal()
    const edited = draftById(draftID)
    if (!edited) return false
    const created = await write(Drafts.SaveAsNode(collection, name, edited))
    if (!created || signal.aborted) return false
    expanded.value[collection] = true
    lastSaveTarget.value = collection
    await bindTabToNode(created.id, edited)
    return true
  }

  // A collection nobody has yet, with this request as its first — one call, so a failure cannot leave
  // an empty collection behind.
  async function saveDraftToNew(collection: string, name: string, draftID: DraftID): Promise<boolean> {
    const signal = snapshot.signal()
    const edited = draftById(draftID)
    if (!edited) return false
    const created = await write(Drafts.SaveAsNewCollection(collection, name, edited))
    if (!created || signal.aborted) return false
    expanded.value[created.collectionId] = true
    lastSaveTarget.value = created.collectionId
    await bindTabToNode(created.id, edited)
    return true
  }

  // A row that closes takes what is inside it with it, so reopening it later looks like the first time.
  function toggleExpand(id: string) {
    const open = !expanded.value[id]
    expanded.value[id] = open
    if (open) return
    const collection = findCollection(tree.value, id)
    for (const inside of walkTree(collection?.children)) expanded.value[inside.collection.id] = false
  }

  // Opens the collections above a node, so that the node can be seen in the tree.
  function reveal(id: string) {
    const above = trailOf(tree.value, id)
    if (above) for (const ancestor of above.ancestors) expanded.value[ancestor.id] = true
  }

  // A plain click previews, ⌘-click keeps a tab, and `background` stages one without switching to it.
  // Answers false when the person kept the edits it would have put aside.
  async function select(id: string, keep = false, background = false): Promise<boolean> {
    if (id === selectedId.value && !keep && !background) return true
    return findCollection(tree.value, id)
      ? tabs.openCollection(id, keep, background)
      : tabs.openNode(id, keep, background)
  }

  /** Opens a collection's Variables section, filtered by an environment. */
  async function openVariables(id: string, envId = '') {
    if (!(await select(id))) return
    varsFilter.value = envId
    pendingSection.value = 'vars'
  }

  const running = ref<{ done: number; total: number; name: string } | null>(null)
  // The last whole run of each collection whose page was shown, live while it goes: the page draws its
  // rows under the requests it ran.
  const lastRuns = shallowRef<Record<string, CollectionRun | null>>({})

  function keepRun(run: CollectionRun) {
    if (!run.nodeId) lastRuns.value = { ...lastRuns.value, [run.collectionId]: run }
  }

  async function loadLastRun(id: string) {
    const held = lastRuns.value[id]
    if (running.value && held && !held.finishedAt) return
    const signal = snapshot.signal()
    const run = await callOrToast(Runs.Last(id, '').cancelOn(signal), 'collections.readFailed')
    // A run that went on meanwhile is newer than the one read.
    if (run === undefined || signal.aborted || lastRuns.value[id] !== held) return
    lastRuns.value = { ...lastRuns.value, [id]: run }
  }

  async function run(nodeId: string, name: string) {
    const signal = snapshot.signal()
    const collection = collectionId.value
    if (!collection || running.value) return
    // The first progress event says how many requests there are; a guess would show a wrong total.
    running.value = { done: 0, total: 0, name }
    const starting = running.value
    const id = await callOrToast(Runs.Run(collection, nodeId).cancelOn(signal), 'collections.runFailed')
    if (signal.aborted || running.value !== starting) return
    if (!id) {
      running.value = null
      return
    }
    // Its first answers may have come before its id.
    if (lastRuns.value[collection]?.id !== id) keepRun(startedRun(id, collection, nodeId))
  }

  function startedRun(id: string, collectionId: string, nodeId: string): CollectionRun {
    return {
      id,
      collectionId,
      nodeId,
      environment: '',
      startedAt: Date.now(),
      finishedAt: 0,
      durationUs: 0,
      passed: 0,
      failed: 0,
      results: [],
    }
  }

  async function stop() {
    await callOrToast(Runs.Stop().cancelOn(snapshot.signal()), 'collections.saveFailed')
  }

  // One request of a run has come back: the counters feed the status bar, and the rows fill the
  // level's page while the run goes.
  function applyRunProgress(progress: RunProgress) {
    if (!running.value || !findCollection(tree.value, progress.collectionId)) return
    running.value = { ...running.value, done: progress.done, total: progress.total }

    const held = lastRuns.value[progress.collectionId]
    const current = held?.id === progress.runId
      ? held
      : startedRun(progress.runId, progress.collectionId, progress.nodeId)
    keepRun({
      ...current,
      environment: progress.environment ?? '',
      results: [...(current.results ?? []), progress.result],
    })
  }

  function applyRunFinished(finished: CollectionRun) {
    // The run is over even when its collection was removed meanwhile.
    running.value = null
    if (!findCollection(tree.value, finished.collectionId)) return
    keepRun(finished)
  }

  // A row of a run, or of a request's history, opens the request with the answer it got; one that
  // never went out opens as a plain card.
  const openRunResult = (result: CollectionRunResult) =>
    openRecordOf(result.nodeId, result.recordId ?? '')

  async function openRecordOf(nodeId: string, recordId: string) {
    const signal = snapshot.signal()
    await select(nodeId)
    if (!recordId || signal.aborted || tabs.activeTab?.ref !== nodeId) return
    // The record is read by the tab it lands in: losing it — pruned history, a cleared database —
    // is not losing the row, and the request is still worth opening.
    await recordInto(tabs.activeId, recordId)
  }

  onScopeDispose(reset)

  return {
    tree,
    reveal,
    selectedId,
    expanded,
    filter,
    lastSaveTarget,
    pendingRename,
    pendingCreate,
    pendingRemove,
    pendingSection,
    varsFilter,
    openVariables,
    trail,
    selected,
    collectionId,
    selectedLevel,
    levelName,
    runNodeId,
    load,
    reset,
    createCollection,
    createNode,
    move,
    rename,
    setDescription,
    saveAuth,
    duplicate,
    remove,
    saveDraft,
    saveDraftToNew,
    toggleExpand,
    inCollections,
    select,
    // Runs.
    running,
    lastRuns,
    loadLastRun,
    run,
    stop,
    applyRunProgress,
    applyRunFinished,
    openRunResult,
  }
})
