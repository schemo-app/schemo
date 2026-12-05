import { rem } from './units'

// Look settings Go writes on a window's address, for windows that draw without loading settings.

/** The four choices, as the settings carry them. */
export interface WindowLook {
  accent: string
  size: string
  mono: string
  monoSize: number
}

/** Reads the ones this window was opened with; a window opened without them is drawn at the defaults. */
export function lookFromUrl(search: string): Partial<WindowLook> {
  const params = new URLSearchParams(search)
  const monoSize = Number(params.get('monoSize'))
  return {
    accent: params.get('accent') ?? '',
    size: params.get('size') ?? '',
    mono: params.get('mono') ?? '',
    monoSize: Number.isFinite(monoSize) ? monoSize : 0,
  }
}

/** Writes them onto the root element, which is where the stylesheet reads them. The code's size is a
 *  length like every other: it goes in the units the layout counts in, so it grows with the window. */
export function applyLook(look: Partial<WindowLook>): void {
  const root = document.documentElement
  if (look.accent) root.dataset.accent = look.accent
  if (look.size) root.dataset.size = look.size
  if (look.mono) root.dataset.mono = look.mono
  if (look.monoSize) root.style.setProperty('--mono-size', rem(look.monoSize))
}
