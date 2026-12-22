import { TabKind, type Collection, type DraftID, type Tab } from '../../bindings/schemo/internal/domain'
import { walkTree } from './collectionTree'

/** Tab strip state; every change returns the new strip and the drafts that fell out, for the caller to delete. */
export interface StripState {
  tabs: Tab[]
  active: string
}

export interface Change extends StripState {
  dropped: DraftID[]
}

export interface OpenInput {
  kind: TabKind
  ref?: string
  draftId?: DraftID
  record?: string
  /** The ⌘-click: a tab of its own rather than the preview slot. */
  newTab?: boolean
  /** Opens without showing it. */
  background?: boolean
}

const PAGES: ReadonlySet<TabKind> = new Set([
  TabKind.TabKindWelcome,
  TabKind.TabKindHistory,
  TabKind.TabKindCapture,
  TabKind.TabKindPubs,
])
const KINDS: ReadonlySet<string> = new Set([...PAGES, TabKind.TabKindRequest, TabKind.TabKindCollections])

export const isPage = (kind: TabKind) => PAGES.has(kind)
export const isTabDraft = (id: string | null | undefined) => id?.startsWith('tab:') ?? false
export const mintDraftId = () => `tab:${crypto.randomUUID()}` as DraftID
const mintTabId = () => crypto.randomUUID()

const draftsOf = (tabs: Tab[]) => tabs.map((tab) => tab.draftId).filter(isTabDraft) as DraftID[]
const indexOf = (tabs: Tab[], id: string) => tabs.findIndex((tab) => tab.id === id)

function done(tabs: Tab[], active: string, dropped: DraftID[] = []): Change {
  // Pinned tabs stand before the others, each group in its own order.
  const sorted = [...tabs.filter((tab) => tab.pinned), ...tabs.filter((tab) => !tab.pinned)]
  return { tabs: sorted, active, dropped }
}

const same = (s: StripState): Change => ({ tabs: s.tabs, active: s.active, dropped: [] })

function insertAfter(tabs: Tab[], after: string, tab: Tab): Tab[] {
  const at = indexOf(tabs, after)
  const next = [...tabs]
  next.splice(at < 0 ? tabs.length : at + 1, 0, tab)
  return next
}

/** A new request with nothing in it. */
function blankTab(): Tab {
  return { id: mintTabId(), kind: TabKind.TabKindRequest, draftId: mintDraftId(), pinned: false, preview: false }
}

/** The tab already about what an open names, or -1: a record by the record, the rest by what it edits. */
export function indexOfSameThing(tabs: Tab[], input: OpenInput): number {
  if (input.record) return tabs.findIndex((tab) => tab.kind === TabKind.TabKindRequest && tab.record === input.record)
  if (input.ref) return tabs.findIndex((tab) => tab.kind === input.kind && tab.ref === input.ref)
  return -1
}

/** The open tab that shows what another one did, or -1. */
export function indexOfSameTab(tabs: Tab[], tab: Tab): number {
  if (isPage(tab.kind)) return tabs.findIndex((one) => one.kind === tab.kind)
  return indexOfSameThing(tabs, { kind: tab.kind, ref: tab.ref, record: tab.record })
}

/** A stored strip as this build can draw it: unknown kinds go, and the shown tab is one that is there. */
export function restored(tabs: Tab[], active: string): Change {
  const kept = tabs.filter((tab) => KINDS.has(tab.kind) && tab.id)
  const dropped = draftsOf(tabs.filter((tab) => !kept.includes(tab)))
  if (kept.length === 0) {
    const blank = blankTab()
    return done([blank], blank.id, dropped)
  }
  return done(kept, indexOf(kept, active) >= 0 ? active : kept[0].id, dropped)
}

/** Shows the thing named, opening a tab for it when none is open. */
export function open(s: StripState, input: OpenInput): Change {
  const show = (id: string) => (input.background ? s.active : id)
  if (isPage(input.kind)) {
    const page = s.tabs.find((tab) => tab.kind === input.kind)
    if (page) return done(s.tabs, show(page.id))
    // A page never takes the preview slot: that slot is for the thing being looked at.
    const tab: Tab = { id: mintTabId(), kind: input.kind, pinned: false, preview: false }
    return done(insertAfter(s.tabs, s.active, tab), show(tab.id))
  }

  const at = indexOfSameThing(s.tabs, input)
  if (at >= 0) {
    const tabs = [...s.tabs]
    if (input.newTab) tabs[at] = { ...tabs[at], preview: false }
    return done(tabs, show(tabs[at].id))
  }

  const tab: Tab = {
    id: mintTabId(),
    kind: input.kind,
    ref: input.ref || undefined,
    record: input.record || undefined,
    draftId: input.draftId ?? (input.kind === TabKind.TabKindRequest ? mintDraftId() : undefined),
    pinned: false,
    preview: !input.newTab,
  }
  const preview = s.tabs.findIndex((one) => one.preview)
  if (input.newTab || preview < 0) return done(insertAfter(s.tabs, s.active, tab), show(tab.id))
  // The old preview steps aside in place, taking its draft with it.
  const tabs = [...s.tabs]
  const dropped = draftsOf([tabs[preview]])
  tabs[preview] = tab
  return done(tabs, show(tab.id), dropped)
}

/** A blank request tab at the end, shown: the strip's "+". */
export function append(s: StripState): Change {
  const tab = blankTab()
  return done([...s.tabs, tab], tab.id)
}

export function activate(s: StripState, id: string): Change {
  return indexOf(s.tabs, id) < 0 ? same(s) : done(s.tabs, id)
}

/** Closes the matching tabs, keeping the shown one when it survives. The last tab may go. */
export function close(s: StripState, named: string, closes: (tab: Tab) => boolean): Change {
  if (indexOf(s.tabs, named) < 0) return same(s)
  const kept = s.tabs.filter((tab) => !closes(tab))
  const dropped = draftsOf(s.tabs.filter((tab) => !kept.includes(tab)))
  if (kept.length === 0) return done([], '', dropped)
  if (indexOf(kept, s.active) >= 0) return done(kept, s.active, dropped)
  const survivor = indexOf(kept, named)
  const at = survivor >= 0 ? survivor : Math.min(Math.max(indexOf(s.tabs, s.active), 0), kept.length - 1)
  return done(kept, kept[at].id, dropped)
}

export const closeOne = (s: StripState, id: string) => close(s, id, (tab) => tab.id === id)

/** Every tab but the named one and the pinned ones. */
export const closeOthers = (s: StripState, id: string) => close(s, id, (tab) => tab.id !== id && !tab.pinned)

/** A tab drawn as its icon alone. These stand first in the row. */
export const isCompact = (tab: Tab) => tab.pinned || tab.kind === TabKind.TabKindCollections

/** The tabs in the order the row draws them. */
export const inRow = (tabs: Tab[]) => [...tabs.filter(isCompact), ...tabs.filter((tab) => !isCompact(tab))]

/** The unpinned tabs drawn after the named one. */
export function onTheRight(tabs: Tab[], id: string): Tab[] {
  const row = inRow(tabs)
  const at = indexOf(row, id)
  return at < 0 ? [] : row.slice(at + 1).filter((tab) => !tab.pinned)
}

export function closeRight(s: StripState, id: string): Change {
  const closing = new Set(onTheRight(s.tabs, id))
  return close(s, id, (tab) => closing.has(tab))
}

function update(s: StripState, id: string, patch: Partial<Tab>): Change {
  const at = indexOf(s.tabs, id)
  if (at < 0) return same(s)
  const tabs = [...s.tabs]
  tabs[at] = { ...tabs[at], ...patch }
  return done(tabs, s.active)
}

/** A pin is never a preview. */
export const pin = (s: StripState, id: string, pinned: boolean) =>
  update(s, id, pinned ? { pinned, preview: false } : { pinned })

/** Takes a preview out of the preview slot for good. */
export const keep = (s: StripState, id: string) => update(s, id, { preview: false })

/** Drags a tab onto another's place, taking its pin; a dragged tab is never a preview. */
export function move(s: StripState, id: string, to: string): Change {
  const from = indexOf(s.tabs, id)
  const target = indexOf(s.tabs, to)
  if (from < 0 || target < 0 || id === to) return same(s)
  const tabs = [...s.tabs]
  const [moved] = tabs.splice(from, 1)
  tabs.splice(target, 0, { ...moved, pinned: s.tabs[target].pinned, preview: false })
  return done(tabs, s.active)
}

/** Duplicates a request tab onto an already-copied draft; the copy is unsaved, so no node gets two editors. */
export function duplicate(s: StripState, id: string, draftId: DraftID): Change {
  const source = s.tabs.find((tab) => tab.id === id)
  if (!source || isPage(source.kind)) return same(s)
  const copy: Tab = { ...source, id: mintTabId(), ref: undefined, draftId, pinned: false, preview: false }
  return done(insertAfter(s.tabs, id, copy), copy.id)
}

/** Points a request tab at the node it was just saved as; the draft it composed goes. */
export function adopt(s: StripState, id: string, nodeId: string): Change {
  const source = s.tabs.find((tab) => tab.id === id)
  if (!source || source.kind !== TabKind.TabKindRequest) return same(s)
  const change = update(s, id, { ref: nodeId, draftId: nodeId as DraftID, preview: false })
  return { ...change, dropped: source.draftId !== nodeId ? draftsOf([source]) : [] }
}

/** Turns the tab of a saved request into one of a new request, over a draft of its own. */
export const detach = (s: StripState, id: string, draftId: DraftID) =>
  update(s, id, { ref: undefined, draftId, preview: false })

/** Puts a closed tab back where it stood, shown. It is never a preview: it was asked for by name. */
export function reopen(s: StripState, tab: Tab, at: number): Change {
  const tabs = [...s.tabs]
  tabs.splice(Math.min(at, tabs.length), 0, { ...tab, preview: false })
  return done(tabs, tab.id)
}

/** Tells whether a tab is about a collection or a saved request that the tree does not hold. */
export function goneFrom(tree: Collection[]): (tab: Tab) => boolean {
  const refs = new Map<string, TabKind>()
  for (const { collection } of walkTree(tree)) {
    refs.set(collection.id, TabKind.TabKindCollections)
    for (const node of collection.items ?? []) refs.set(node.id, TabKind.TabKindRequest)
  }
  return (tab) => !!tab.ref && refs.get(tab.ref) !== tab.kind
}

/** Closes the tabs whose collection or saved request is gone from the tree. */
export function reconcile(s: StripState, tree: Collection[]): Change {
  const gone = goneFrom(tree)
  const kept = s.tabs.filter((tab) => !gone(tab))
  if (kept.length === s.tabs.length) return same(s)
  const dropped = draftsOf(s.tabs.filter(gone))
  if (kept.length === 0) return done([], '', dropped)
  if (indexOf(kept, s.active) >= 0) return done(kept, s.active, dropped)
  const at = Math.min(Math.max(indexOf(s.tabs, s.active), 0), kept.length - 1)
  return done(kept, kept[at].id, dropped)
}
