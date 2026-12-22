import { computed, ref, shallowRef, watch, type Ref } from 'vue'
import { tryOnScopeDispose, useEventListener, useMutationObserver, useResizeObserver, useTimeoutFn } from '@vueuse/core'
import { askedWidth, carryTo, fitWidths, freezeWidths, owedWidth, settleOffset } from '../lib/tabWidths'

const COMPACT_W = 32
const GAP = 2
const TOOLS_ROOM = 50
const OVERFLOW_ROOM = 56
// The close button and the gap before it.
const CLOSE_ROOM = 27

/** A tab as the row sizes it. */
export interface RowTab {
  id: string
  /** Pinned and collection tabs: a fixed square, never shrunk and never sent to the menu. */
  compact: boolean
  title: string
  method: string
}

/** Where a shown tab stands in the row. */
export interface TabSlot {
  /** Without the gap after the tab. */
  width: number
  /** Narrower than it asks: its title fades out. */
  cut: boolean
  /** The whole title fits as long as nothing stands after it. */
  whole: boolean
  tiny: boolean
  compact: boolean
  /** Too narrow for the title and a close button side by side. */
  narrow: boolean
}

interface Carry {
  id: string
  /** The row as it stood when the tab was picked up. */
  ids: string[]
  widths: number[]
  from: number
  target: number
  dx: number
  moved: boolean
}

let pen: CanvasRenderingContext2D | null | undefined

/** Text widths in the fonts tab labels draw with, at the root's size; outside a browser, a guess. */
function measurer() {
  if (typeof getComputedStyle !== 'function') {
    const guess = (text: string) => text.length * 7.4
    return { unit: 1, title: guess, method: guess }
  }
  const root = getComputedStyle(document.documentElement)
  const px = Number.parseFloat(root.fontSize) || 16
  pen ??= document.createElement('canvas').getContext('2d')
  const width = (font: string) => (text: string) => {
    if (!pen) return (text.length * 7.4 * px) / 16
    pen.font = font
    return pen.measureText(text).width
  }
  return {
    unit: px / 16,
    // At the active tab's weight, so turning to a tab never widens it.
    title: width(`600 ${(px * 13) / 16}px ${getComputedStyle(document.body).fontFamily}`),
    method: width(`550 ${(px * 12) / 16}px ${root.getPropertyValue('--mono').trim() || 'monospace'}`),
  }
}

/** Sizes tabs to their content, keeps recently used ones visible when the row overflows, and carries
 *  a tab along the row to reorder it. */
export function useTabRow(opts: {
  tabs: () => RowTab[]
  activeId: () => string
  /** The strip whose width the tabs share. */
  strip: Readonly<Ref<HTMLElement | null>>
  /** A tab dropped onto another's place. */
  move: (id: string, onto: string) => unknown
}) {
  const stripEl = opts.strip
  const stripW = ref(0)
  const recent = ref<string[]>([])
  const frozen = ref<Record<string, number> | null>(null)
  // Measured again when the interface size or the code font changes.
  const measure = shallowRef(measurer())
  const noAnim = ref(false)
  const quiet = useTimeoutFn(() => (noAnim.value = false), 20, { immediate: false })

  // Widths the layout changes, rather than a tab action, snap instead of easing after the window.
  function snap(): void {
    noAnim.value = true
    quiet.start()
  }

  watch(opts.activeId, (id) => {
    if (id) recent.value = [id, ...recent.value.filter((used) => used !== id)]
  }, { immediate: true })

  const asked = computed(() => {
    const { unit, title, method } = measure.value
    const widths = new Map<string, number>()
    for (const tab of opts.tabs()) {
      if (tab.compact) continue
      // A page tab's mark is its icon, drawn at 16 units.
      const mark = tab.method ? method(tab.method) : 16 * unit
      widths.set(tab.id, askedWidth(mark, title(tab.title), unit))
    }
    return { unit, widths }
  })

  const layout = computed(() => {
    const all = opts.tabs()
    const pins = all.filter((tab) => tab.compact)
    const movable = all.filter((tab) => !tab.compact)
    const { unit, widths: wants } = asked.value
    const askedOf = (id: string) => wants.get(id) ?? 0
    const owed = (id: string) => owedWidth(askedOf(id), unit)
    const room = Math.max(0, (stripW.value || 900) - TOOLS_ROOM - pins.length * (COMPACT_W + GAP) - (pins.length ? 19 : 0))
    const overflowing = movable.reduce((total, tab) => total + owed(tab.id), 0) > room
    const available = Math.max(0, room - (overflowing ? OVERFLOW_ROOM : 0))
    let visible = movable
    if (overflowing) {
      const candidates = new Set(movable.map((tab) => tab.id))
      const keep = new Set<string>()
      let used = 0
      for (const id of [opts.activeId(), ...recent.value, ...candidates]) {
        if (!candidates.has(id) || keep.has(id)) continue
        if (keep.size && used + owed(id) > available) break
        keep.add(id)
        used += owed(id)
      }
      visible = movable.filter((tab) => keep.has(tab.id))
    }
    const order = visible.map((tab) => tab.id)
    const held = frozen.value
    const fit = fitWidths(order.map(askedOf), available, unit, order.map((id) => held?.[id]))
    const slots = new Map<string, TabSlot>(order.map((id, i) => {
      const width = fit.widths[i]
      return [id, { width: width - GAP, cut: fit.cut[i], whole: width + CLOSE_ROOM * unit >= askedOf(id), tiny: width < 60 * unit, compact: width < 96 * unit, narrow: width < 132 * unit }]
    }))
    return {
      ids: new Set([...pins.map((tab) => tab.id), ...order]),
      order,
      widths: fit.widths,
      slots,
      hidden: movable.length - visible.length,
    }
  })

  useResizeObserver(stripEl, () => {
    snap()
    stripW.value = stripEl.value?.clientWidth ?? 0
  })

  useMutationObserver(
    () => (typeof document === 'undefined' ? null : document.documentElement),
    () => {
      snap()
      measure.value = measurer()
    },
    { attributes: true, attributeFilter: ['data-size', 'data-mono'] }
  )

  // A tab the row has not had before ends the hold, as the row is laid out afresh for it.
  watch(() => opts.tabs().map((tab) => tab.id), (ids, before) => {
    if (ids.some((id) => !before.includes(id))) frozen.value = null
  })

  /** Plans holding the row through closing a tab. The hold it returns puts the plan in force once the
   *  tab is gone and names the tab in its place; it lasts until the pointer leaves or a tab is added. */
  function freeze(id: string): (() => string) | null {
    const plan = freezeWidths(layout.value.order, layout.value.widths, id)
    if (!plan) return null
    return () => {
      frozen.value = plan.held
      return plan.next
    }
  }

  const release = () => (frozen.value = null)

  const carry = ref<Carry | null>(null)
  const settle = ref<{ id: string; off: number } | null>(null)
  const fade = useTimeoutFn(() => (settle.value = null), 45, { immediate: false })
  let held: Carry | null = null
  let start = 0

  /** Picks a tab up under the pointer; it is carried once the pointer has gone 5px. */
  function press(e: PointerEvent, id: string): void {
    const { order, widths } = layout.value
    const from = order.indexOf(id)
    if (e.button !== 0 || from < 0) return
    start = e.clientX
    held = { id, ids: order, widths, from, target: from, dx: 0, moved: false }
  }

  // The selection is the window's while a carry is on, and is given back by whatever ends it.
  function cancel(): void {
    if (held?.moved) document.body.style.userSelect = ''
    held = null
    carry.value = null
  }

  useEventListener(window, 'pointermove', (e: PointerEvent) => {
    if (!held) return
    const raw = e.clientX - start
    if (!held.moved && Math.abs(raw) < 5) return
    if (!held.moved) document.body.style.userSelect = 'none'
    held = { ...held, ...carryTo(held.widths, held.from, raw), moved: true }
    carry.value = held
  })

  useEventListener(window, 'pointerup', async () => {
    const done = held
    if (!done?.moved) {
      cancel()
      return
    }
    held = null
    document.body.style.userSelect = ''
    const off = settleOffset(done.widths, done.from, done.target, done.dx)
    noAnim.value = true
    try {
      if (done.target !== done.from) await opts.move(done.id, done.ids[done.target])
    } finally {
      // Let go only now: the picture already shows the new order, so nothing jumps meanwhile.
      carry.value = null
      settle.value = { id: done.id, off }
      quiet.start()
      fade.start()
    }
  })
  useEventListener(window, 'pointercancel', cancel)
  useEventListener(window, 'keydown', (e: KeyboardEvent) => {
    if (e.key !== 'Escape' || !held) return
    e.preventDefault()
    cancel()
  })
  tryOnScopeDispose(cancel)

  /** How far a tab stands off its place: the carried one follows the pointer, the ones it passed give
   *  way by its width, and a dropped one settles in from where it was let go. */
  function offsetOf(id: string): number {
    if (settle.value?.id === id) return settle.value.off
    const carried = carry.value
    if (!carried) return 0
    const at = carried.ids.indexOf(id)
    if (at === carried.from) return carried.dx
    if (carried.from < at && at <= carried.target) return -carried.widths[carried.from]
    if (at >= 0 && carried.target <= at && at < carried.from) return carried.widths[carried.from]
    return 0
  }

  return {
    visibleIds: computed(() => layout.value.ids),
    hiddenCount: computed(() => layout.value.hidden),
    slotOf: (id: string): TabSlot | undefined => layout.value.slots.get(id),
    freeze,
    release,
    press,
    offsetOf,
    carried: computed(() => carry.value?.id ?? ''),
    settling: computed(() => settle.value?.id ?? ''),
    noAnim,
  }
}
