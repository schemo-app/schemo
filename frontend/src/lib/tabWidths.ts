// Tab widths for the window's strip, in pixels, each counting the gap after its tab. A tab is as wide
// as its content asks, up to a cap; a row that runs short makes every tab give way in proportion.

// At a 16px root: padding, the gap after the mark, room after the title, the gap before the close
// button, the button, padding, and the gap to the next tab.
const CHROME = 12 + 7 + 12 + 7 + 20 + 7 + 2
const CAP = 240
const OWED = 96

const sum = (values: number[]) => values.reduce((total, value) => total + value, 0)

/** What a tab's content asks for, from the measured widths of its mark (method or icon) and title. */
export function askedWidth(mark: number, title: number, unit = 1): number {
  return Math.round(CHROME * unit + mark + title)
}

/** The least a tab is given: enough to read by, or all it asks where that is less. A row that cannot give
 *  every tab this much sends some to the overflow menu. */
export function owedWidth(asked: number, unit = 1): number {
  return Math.min(asked, Math.round(OWED * unit))
}

export interface Fit {
  widths: number[]
  /** Given less than it asked for, the cap included: its title fades out where it is cut. */
  cut: boolean[]
}

/** Fits tabs into the room at what they ask, up to the cap. Past the room every tab shrinks by the same
 *  factor, none below what it is owed, and what such a tab keeps comes out of the others. */
export function fitWidths(asked: number[], room: number, unit = 1, held: (number | undefined)[] = []): Fit {
  const natural = asked.map((width) => Math.min(width, Math.round(CAP * unit)))
  const floors = natural.map((width) => owedWidth(width, unit))
  let fitted = natural
  if (sum(natural) > room) {
    const floored = new Set<number>()
    let scale = 0
    let before: number
    do {
      before = floored.size
      const rest = sum(natural.filter((_, i) => !floored.has(i)))
      const kept = sum(floors.filter((_, i) => floored.has(i)))
      scale = rest > 0 ? Math.max(0, room - kept) / rest : 0
      natural.forEach((width, i) => {
        if (width * scale < floors[i]) floored.add(i)
      })
    } while (floored.size > before)
    fitted = natural.map((width, i) => (floored.has(i) ? floors[i] : Math.floor(width * scale)))
  }
  const widths = fitted.map((width, i) => held[i] ?? width)
  return { widths, cut: widths.map((width, i) => width < asked[i]) }
}

/** The widths held while a tab closes under the pointer: the tab taking its place (the right neighbour,
 *  or the left one when it was last) takes its room, so its close button lands under the pointer. */
export function freezeWidths(
  ids: string[],
  widths: number[],
  closing: string
): { held: Record<string, number>; next: string } | null {
  const at = ids.indexOf(closing)
  if (at < 0) return null
  const held: Record<string, number> = {}
  ids.forEach((id, i) => {
    if (i !== at) held[id] = widths[i]
  })
  const right = at + 1 < ids.length
  const next = right ? ids[at + 1] : (ids[at - 1] ?? '')
  if (next) held[next] = right ? widths[at] : widths[at - 1] + widths[at]
  return { held, next }
}

/** Where a tab carried by dx lands among tabs of the given widths. The carry stays inside the row, and
 *  the tab passes a neighbour once its leading edge crosses the neighbour's middle, at either end too. */
export function carryTo(widths: number[], from: number, dx: number): { dx: number; target: number } {
  const lefts = widths.map((_, i) => sum(widths.slice(0, i)))
  const offset = Math.min(Math.max(dx, -lefts[from]), sum(widths) - lefts[from] - widths[from])
  const left = lefts[from] + offset
  const right = left + widths[from]
  let target = from
  for (let i = from + 1; i < widths.length; i++) if (right > lefts[i] + widths[i] / 2) target = i
  for (let i = from - 1; i >= 0; i--) if (left < lefts[i] + widths[i] / 2) target = i
  return { dx: offset, target }
}

/** How far a carried tab still stands from its new place when let go: the settle closes that gap. */
export function settleOffset(widths: number[], from: number, target: number, dx: number): number {
  if (target > from) return dx - sum(widths.slice(from + 1, target + 1))
  return dx + sum(widths.slice(target, from))
}
