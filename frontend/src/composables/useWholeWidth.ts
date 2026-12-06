import { nextTick, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { useResizeObserver } from '@vueuse/core'

/** A fractional width blurs the glyphs laid out after the box, so `--whole-width` on it holds its
 *  natural width rounded up to a whole pixel, measured again on resize and when `redo` changes. */
export function useWholeWidth(target: MaybeRefOrGetter<HTMLElement | null | undefined>, redo: () => unknown) {
  function hold() {
    const box = toValue(target)
    if (!box) return
    box.style.setProperty('--whole-width', '0px')
    const natural = box.getBoundingClientRect().width
    box.style.setProperty('--whole-width', `${Math.ceil(natural - 0.01)}px`)
  }

  useResizeObserver(target, hold)
  watch(redo, () => void nextTick(hold))
}
