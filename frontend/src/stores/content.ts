import { computed, effectScope, reactive, ref, shallowReactive, shallowRef, watch, type ComputedRef, type Ref } from 'vue'
import { TabKind, type CollectionNode, type Draft, type DraftID, type Record as RequestRecord, type ResponseExample, type Tab } from '../../bindings/schemo/internal/domain'
import { Drafts, type Editor } from '../../bindings/schemo/internal/request'
import type { RequestSource } from '../lib/requestSource'
import { freshResponseView, type ResponseViewState } from '../lib/responseView'
import { failureOf, t } from '../i18n'
import { callOrToast } from '../lib/calls'
import { useDraft } from '../composables/useDraft'
import { useNodeExamples } from '../composables/useNodeExamples'
import { useShownRecord } from '../composables/useShownRecord'
import type { RecordView } from '../lib/requestRecord'

export interface TabInstance {
  kind: TabKind
  reading: Ref<boolean>
  warm(): Promise<void>
  ensure(): Promise<void>
  close(): void
}

/** A request tab: the draft it edits, the node it is bound to, and the answer it shows. Sending and
 *  editing are the draft's own. */
export interface RequestInstance extends TabInstance {
  kind: typeof TabKind.TabKindRequest
  /** The tab as the strip has it now: keeping, pinning and saving it change it under the same id. */
  tab: Ref<Tab>
  node: Ref<CollectionNode | null>
  draft: ReturnType<typeof useDraft>
  responseView: Ref<ResponseViewState>
  saveNode(): Promise<boolean>
  discardNode(): Promise<boolean>
  /** Takes the request this tab's draft was just saved as; the answer and a live exchange stay. */
  adopt(opened: Editor, sent: Draft): void
  /** Keeps unsaved edits of a request that is gone, as a new request under a draft of its own. */
  detach(id: DraftID): void
  /** Reads the saved request again, after something outside the tab may have changed it. */
  refresh(): Promise<void>
  unsaved: ComputedRef<boolean>
  responses: Ref<ResponseExample[]>
  saveExamples(list: ResponseExample[]): void
  flushExamples(): Promise<void>
  record: Ref<RequestRecord | null>
  response: ComputedRef<RecordView | null>
  showRecord(record: RequestRecord | string): Promise<void>
}

export interface PageInstance extends TabInstance {
  kind:
    | typeof TabKind.TabKindCollections
    | typeof TabKind.TabKindHistory
    | typeof TabKind.TabKindCapture
    | typeof TabKind.TabKindPubs
}

export type AnyInstance = RequestInstance | PageInstance

const instances = shallowReactive(new Map<string, AnyInstance>())

export const leavePending = ref<null | { name: string; tabId: string; draft: boolean; resolve: (ok: boolean) => void }>(null)

/** A save that would replace a version of the request its editor has not seen. */
export const newerPending = ref<null | { name: string; tabId: string; resolve: (answer: NewerAnswer) => void }>(null)
export type NewerAnswer = 'replace' | 'reload' | 'cancel'

function askNewer(tabId: string, name: string): Promise<NewerAnswer> {
  if (newerPending.value) return Promise.resolve('cancel')
  return new Promise((resolve) => (newerPending.value = { name: name || t('collections.unnamedRequest'), tabId, resolve }))
}

export function answerNewer(answer: NewerAnswer) {
  const pending = newerPending.value
  newerPending.value = null
  pending?.resolve(answer)
}

/** The instance of a tab, or null when it has never been opened. */
export function contentOf(id: string): AnyInstance | null {
  return instances.get(id) ?? null
}

/** The request a tab holds, or null for a page and for a tab that has never been opened. */
export function requestOf(id: string): RequestInstance | null {
  const instance = instances.get(id)
  return instance?.kind === TabKind.TabKindRequest ? instance : null
}

function* openRequests(): Generator<RequestInstance> {
  for (const instance of instances.values()) {
    if (instance.kind === TabKind.TabKindRequest) yield instance
  }
}

/** The draft a tab is editing under that id, as it stands in the window. */
export function draftById(id: DraftID): Draft | null {
  for (const { draft } of openRequests()) {
    if (draft.current.value?.id === id) return draft.current.value
  }
  return null
}

/** The open tabs editing one of these saved requests. */
export function editorsOf(ids: ReadonlySet<string>): RequestInstance[] {
  return [...openRequests()].filter(({ node }) => node.value && ids.has(node.value.id))
}

/** The instance that owns a send — the one that claimed it, and the one the answer belongs to. */
export function ownerOf(sendId: string): RequestInstance | null {
  for (const instance of openRequests()) {
    if (instance.draft.sentIds.value.includes(sendId)) return instance
  }
  return null
}

export function refreshStreamPreviews(record: RequestRecord) {
  for (const instance of openRequests()) {
    const shown = instance.record.value
    if (shown?.id !== record.id || !shown.active) continue
    if (instance.draft.pendingSendId.value !== record.id) void instance.showRecord(record)
  }
}

/** Forgets a tab's content: its buffers stop, its record and its node go. */
export function dropContent(id: string) {
  const instance = instances.get(id)
  if (!instance) return
  instances.delete(id)
  instance.close()
  const pending = leavePending.value
  if (pending?.tabId === id) {
    leavePending.value = null
    pending.resolve(false)
  }
  if (newerPending.value?.tabId === id) answerNewer('cancel')
}

// Concurrent callers share the complete load; warming reads only the draft for the title.
const ensured = new WeakMap<AnyInstance, Promise<void>>()

// The tabs Go has just made can show their editor before the empty draft is loaded.
const bornEmpty = new Set<string>()

/** Names a tab Go has just made blank, before anything is read for it. */
export function markBornEmpty(id: string) {
  bornEmpty.add(id)
}

/** Brings a tab's title up: the strip draws every tab, and a request tab's address is in its draft. */
export async function warmContent(tab: Tab): Promise<AnyInstance> {
  const known = instances.get(tab.id)
  if (known) {
    if (known.kind === TabKind.TabKindRequest) known.tab.value = tab
    await known.warm()
    return known
  }
  const scope = effectScope(true)
  const made = scope.run(() =>
    tab.kind === TabKind.TabKindRequest ? requestInstance(tab) : pageInstance(tab)
  )!
  const close = made.close
  made.close = () => {
    scope.stop()
    close()
  }
  instances.set(tab.id, made)
  await made.warm()
  return made
}

/** Makes sure the tab being shown has somewhere for it to be drawn from. */
export async function ensureContent(tab: Tab): Promise<AnyInstance> {
  const made = await warmContent(tab)
  let ready = ensured.get(made)
  if (!ready) {
    ready = made.ensure()
    ensured.set(made, ready)
  }
  await ready
  return made
}

/** Drops every instance a strip no longer holds. */
export function keepOnly(ids: string[]) {
  const alive = new Set(ids)
  for (const id of [...instances.keys()]) {
    if (!alive.has(id)) dropContent(id)
  }
}

/** Writes down every draft's last keystrokes: the window is hiding, or the workspace is changing. */
export async function flushAll() {
  for (const { draft } of openRequests()) await draft.flush()
}

/** Shows a stored record in the tab named — a run row's answer, a history row's. */
export async function recordInto(tabId: string, recordId: string) {
  await requestOf(tabId)?.showRecord(recordId)
}

const bareResponseView = ref<ResponseViewState>(freshResponseView())

/** Which reading of the answer is on screen — the pane's own, or the window's when it has none. */
export function viewState(pane: RequestSource | null): ResponseViewState {
  return pane?.responseView ?? bareResponseView.value
}

export function setViewState(pane: RequestSource | null, partial: Partial<ResponseViewState>) {
  if (pane) pane.setResponseView(partial)
  else bareResponseView.value = { ...bareResponseView.value, ...partial }
}

/** A record rewritten outside the window — a cookie write undone — reaches the tab showing it. */
export function adoptRecord(fresh: RequestRecord) {
  for (const instance of openRequests()) {
    if (instance.response.value?.id === fresh.id) void instance.showRecord(fresh)
  }
}

/** Something changed saved requests: the open ones are read again. */
export async function refreshRequests() {
  await Promise.all([...openRequests()].map((instance) => instance.refresh()))
}

/** The active tab's draft writes its scripts down and reads the chain back — a workspace switch
 *  asks for the two of them at once, the way it did when there was one draft. */
export async function reloadScripts() {
  for (const { draft } of openRequests()) await draft.loadScripts()
}

// A tab with unsaved work is asked about before it is left; the answer is awaited by whoever asks.
export function askUnsaved(tabId: string): Promise<boolean> {
  const instance = requestOf(tabId)
  if (!instance?.unsaved.value) return Promise.resolve(true)
  const node = instance.node.value
  const name = node ? node.name || t('collections.unnamedRequest') : ''
  if (leavePending.value) return Promise.resolve(false)
  return new Promise((resolve) => (leavePending.value = { name, tabId, draft: !node, resolve }))
}

export async function answerUnsaved(action: 'save' | 'discard' | 'cancel') {
  const pending = leavePending.value
  if (!pending) return
  leavePending.value = null
  if (action === 'cancel') return pending.resolve(false)
  const instance = requestOf(pending.tabId)
  if (!pending.draft && instance?.node.value) {
    pending.resolve(action === 'save' ? await instance.saveNode() : await instance.discardNode())
    return
  }
  // A draft has no row of its own: "save" is the save panel's, which the window opens once the tab
  // stays; "don't save" lets the tab be closed as it stands.
  pending.resolve(action === 'discard')
}

/** The pane's view of an instance: the draft's own refs and calls, unwrapped by `reactive`, and the
 *  answers that are the tab's rather than the draft's. */
export function paneSource(instance: RequestInstance) {
  // What the pane has no business with: the buffer's own plumbing and the send's bookkeeping.
  const { load, settle, refresh, replaceNewer, detach, discard, abandon, sentIds, claim, opened, finishSend, refuseSend, follow, chain, current, ...draft } = instance.draft

  return reactive({
    ...draft,
    draftSnapshot: () => current.value,
    draftId: computed(() => current.value?.id ?? null),
    nodeId: computed(() => instance.node.value?.id ?? null),
    // Bound to a saved request: it can inherit auth, and it is saved in place rather than as new.
    bound: computed(() => instance.node.value !== null),
    bodyFields: computed(() => instance.node.value?.bodyFields ?? []),
    responses: instance.responses,
    saveExamples: instance.saveExamples,
    flushExamples: instance.flushExamples,
    saveNode: instance.saveNode,
    dirty: instance.draft.changed,
    record: instance.response,
    responseView: instance.responseView,
    setResponseView: (partial: Partial<ResponseViewState>) => {
      instance.responseView.value = { ...instance.responseView.value, ...partial }
    },
  })
}

function requestInstance(opening: Tab): RequestInstance {
  const tab = shallowRef(opening)
  let closed = false
  const node = ref<CollectionNode | null>(null)

  const shown = useShownRecord(() => closed)
  // Every request tab starts with a read, except a blank one Go has just made.
  const reading = ref(!bornEmpty.delete(opening.id))
  const responseView = ref<ResponseViewState>(freshResponseView())
  // A saved request's draft goes by the request's own id.
  const id = () => (tab.value.ref || tab.value.draftId) as DraftID

  const draft = useDraft({
    finished: shown.show,
    scriptsLevel: id,
  })

  const { responses, saveExamples, flushExamples } = useNodeExamples(node)

  async function read(): Promise<boolean> {
    const call = Drafts.Open(id())
    const opened = await callOrToast(call, tab.value.ref ? 'collections.readFailed' : 'request.readFailed')
    if (!opened || closed) return false
    node.value = opened.node ?? null
    draft.load(opened)
    return true
  }

  // One reading even under two askers — the strip warms the tab and the pane opens it in the same
  // breath, and a second snapshot could land over a draft the first has already shown.
  let reads: Promise<void> | null = null

  function open(): Promise<void> {
    if (closed) return Promise.resolve()
    if (draft.current.value) return Promise.resolve()
    if (reads) return reads
    reads = (async () => {
      try {
        if (id()) await read()
      } finally {
        reads = null
      }
    })()
    return reads
  }

  // Counts the saves begun and ended, so that a read which crossed one is known to be old.
  let saves = 0

  // Saving is its own gesture: sending a bound request does not write it into the collection.
  async function saveNode(): Promise<boolean> {
    // A draft write still under way would bring back the edits this save ends.
    await draft.flush()
    const edited = draft.current.value
    if (!node.value || !edited || closed) return false
    if (draft.outdated.value) return saveOverNewer()

    let stale = false
    const saving = Drafts.SaveNode(edited).catch((error: unknown) => {
      stale = failureOf(error)?.code === 'staleRevision'
      if (stale) return null
      throw error
    })
    saves++
    const saved = await callOrToast(saving, 'collections.saveFailed')
    saves++
    if (stale) {
      // Changed a moment ago, and the news of it has not arrived yet.
      await refresh()
      return draft.outdated.value && saveOverNewer()
    }
    if (!saved || closed) return false
    node.value = saved.node ?? null
    draft.settle(saved, edited)
    return true
  }

  async function saveOverNewer(): Promise<boolean> {
    const answer = await askNewer(tab.value.id, node.value?.name ?? '')
    if (closed || answer === 'cancel') return false
    if (answer === 'reload') {
      await discardNode()
      return false
    }
    draft.replaceNewer()
    return saveNode()
  }

  async function refresh() {
    if (!node.value || closed) return
    await draft.flush()
    const at = saves
    const opened = await Drafts.Open(id()).catch(() => null)
    // A save of our own that came between is announced as well, and that news brings another read.
    if (!opened?.saved || !node.value || closed || at !== saves || at % 2) return
    node.value = opened.node ?? null
    draft.refresh(opened)
  }

  function adopt(opened: Editor, sent: Draft) {
    node.value = opened.node ?? null
    draft.settle(opened, sent)
  }

  function detach(draftId: DraftID) {
    node.value = null
    tab.value = { ...tab.value, ref: undefined, draftId, preview: false }
    draft.detach(draftId)
  }

  // Edits taken back by hand leave nothing to protect from the newer version.
  watch(draft.changed, (changed) => {
    if (!changed && draft.outdated.value) void refresh()
  })

  /** Goes back to the request as it is saved, without the edits. */
  async function discardNode() {
    if (closed || !(await draft.discard())) return false
    return read()
  }

  const unsaved = computed(() =>
    draft.changed.value && (node.value !== null || (!tab.value.preview && !!draft.current.value?.url))
  )
  const instance: RequestInstance = {
    kind: TabKind.TabKindRequest,
    tab,
    node,
    draft,
    responseView,
    saveNode,
    discardNode,
    adopt,
    detach,
    refresh,
    unsaved,
    record: shown.record,
    warm: open,
    async ensure() {
      // Taken before the tab opens, so that a record shown meanwhile is not overwritten by this one.
      const turn = shown.ask()
      try {
        await open()
        if (tab.value.record && !closed) await shown.load(tab.value.record, turn)
      } finally {
        reading.value = false
      }
    },
    response: shown.response,
    reading,
    showRecord: shown.show,
    responses,
    saveExamples,
    flushExamples,
    close: () => {
      closed = true
      shown.cancel()
      void flushExamples()
      draft.abandon()
    },
  }
  return instance
}

function pageInstance(tab: Tab): PageInstance {
  return {
    kind: tab.kind as PageInstance['kind'],
    reading: ref(false),
    // A page draws the window's own store, already there: it has nothing of its own to open.
    warm: () => Promise.resolve(),
    ensure: () => Promise.resolve(),
    close: () => undefined,
  }
}
