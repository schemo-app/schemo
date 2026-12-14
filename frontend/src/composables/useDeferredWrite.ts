import { onBeforeUnmount, ref } from 'vue'
import { useTimeoutFn } from '@vueuse/core'

/** How long typing pauses before what was typed is written. */
export const FLUSH_MS = 400

/** Writes after a pause, or at once on `flush` and unmount; `cancel` drops a pending write. A write
 *  that answers false did not save, and what was typed stays to be written by the next flush. */
export function useDeferredWrite(write: () => Promise<boolean>, delay = FLUSH_MS) {
  const dirty = ref(false)
  // A cancel during a write: the text that failed is not the caller's any more.
  let dropped = 0
  const timer = useTimeoutFn(() => void flush(), delay, { immediate: false })

  /** Marks the text as changed; with `later` false the write waits for a `flush` of its own. */
  function touch(later = true) {
    dirty.value = true
    if (later) timer.start()
  }

  async function flush() {
    timer.stop()
    if (!dirty.value) return
    // Cleared before the write and not after it: a keystroke that arrives while the save travels is
    // an edit the next pause has to write again.
    dirty.value = false
    const at = dropped
    if (!(await write()) && at === dropped) dirty.value = true
  }

  function cancel() {
    timer.stop()
    dropped += 1
    dirty.value = false
  }

  onBeforeUnmount(() => void flush())

  return { dirty, touch, flush, cancel }
}
