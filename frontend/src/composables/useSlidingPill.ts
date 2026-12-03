import { nextTick, onMounted, ref, watch, type Ref } from 'vue'
import { unrefElement, useMutationObserver, useResizeObserver } from '@vueuse/core'

/** Positions the sliding pill behind the active option of a segmented control. */
export function useSlidingPill(root: Readonly<Ref<HTMLElement | null>>, chosen: string, follow: () => unknown) {
  const style = ref<Record<string, string>>({})
  const ready = ref(false)

  // The root may be a component (reka's TabsList): its element is what gets measured.
  const element = () => unrefElement(root) ?? null

  // The first position is drawn without motion: the transition is switched on only once the browser
  // has computed the pill where it stands, or opening a control would slide the pill in from its corner.
  let arming = false
  async function arm() {
    if (ready.value || arming) return
    arming = true
    await nextTick()
    element()?.querySelector<HTMLElement>('.slide-mark')?.getBoundingClientRect()
    ready.value = true
  }

  /** Recalculates position and dimensions of the sliding pill relative to the active option. */
  function place(): void {
    const option = element()?.querySelector<HTMLElement>(chosen)
    if (!option) {
      style.value = { ...style.value, opacity: '0' }
      void arm()
      return
    }

    style.value = {
      transform: `translate(${option.offsetLeft}px, ${option.offsetTop}px)`,
      width: `${option.offsetWidth}px`,
      height: `${option.offsetHeight}px`,
      opacity: '1',
    }
    void arm()
  }

  watch([follow, root], place, { flush: 'post', immediate: true })

  useResizeObserver(element, place)
  // A choice made elsewhere (reka flips data-state) moves the pill; the pill's own restyling does not.
  useMutationObserver(
    element,
    (records) => {
      const pill = element()?.querySelector('.slide-mark')
      if (!records.every((record) => record.target === pill)) place()
    },
    { attributes: true, subtree: true, attributeFilter: ['class', 'data-state'] }
  )
  onMounted(place)

  return { style, ready }
}