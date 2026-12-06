import { computed, ref } from 'vue'
import type { Record as RequestRecord } from '../../bindings/schemo/internal/domain'
import { History } from '../../bindings/schemo/internal/request'
import { callOrToast } from '../lib/calls'
import { readMissingBodies, recordView, type RecordBodies } from '../lib/requestRecord'

// A failed record is the caller's to handle; a failed body only leaves that body empty.
async function readRecord(id: string): Promise<{ record: RequestRecord; bodies: RecordBodies }> {
  const record = await History.Record(id)
  // A body pruned or withheld is not a record lost: it opens with what is left of it.
  const bodies = await readMissingBodies(record, (side) => History.Body(id, side).catch(() => undefined))
  return { record, bodies }
}

/** The answer a request tab shows. Several things ask to show one — a send finishing, a row of the
 *  history, the tab opening — and the last to ask wins: a read that lands after a newer ask is
 *  dropped. */
export function useShownRecord(isClosed: () => boolean) {
  const record = ref<RequestRecord | null>(null)
  const bodies = ref<RecordBodies>({})
  let latest = 0

  const response = computed(() => (record.value ? recordView(record.value, bodies.value) : null))

  /** Takes a place in the line of askers; a read started under it lands only if nobody asks after. */
  const ask = () => ++latest

  /** Reads a record by name and shows it, unless a newer ask or the tab's closing came first. */
  async function load(id: string, turn: number) {
    const read = await callOrToast(readRecord(id), 'response.openFailed')
    if (!read || isClosed() || turn !== latest) return
    record.value = read.record
    bodies.value = read.bodies
  }

  /** Shows a record: one in hand at once, its bodies as soon as they are read. */
  async function show(shown: RequestRecord | string) {
    const turn = ask()
    if (isClosed()) return
    if (typeof shown !== 'string') {
      bodies.value = {}
      record.value = shown
      if (shown.active || shown.skipped) return
    }
    await load(typeof shown === 'string' ? shown : shown.id, turn)
  }

  /** Drops whatever is still being read. */
  const cancel = () => void ask()

  return { record, response, show, ask, load, cancel }
}
