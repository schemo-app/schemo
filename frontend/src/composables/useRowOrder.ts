import { computed, nextTick, type Ref } from 'vue'
import { useSlotDrag } from './useSlotDrag'

/** What a row wears while a drag is on: the class the stylesheet dresses, and how far off its slot
 *  it stands — the one number that dress reads. */
export interface RowState {
  class: Record<string, boolean>
  style: Record<string, string>
}

const STILL: RowState = { class: {}, style: {} }

interface RowOrderOptions {
  /** The rows of one table, in the order they stand; an id is all a drag needs of a row. */
  rows: () => { id: string }[]
  table: Ref<HTMLElement | null>
  move: (id: string, position: number) => Promise<unknown>
}

/** Drag-reordering of kv table rows by the handle each row shows on hover. */
export function useRowOrder({ rows, table, move }: RowOrderOptions) {
  const { drag, settle, noAnim, press, offsetOf } = useSlotDrag({
    axis: 'y',
    cursor: 'grabbing',
    ids: () => rows().map((row) => row.id),
    size: (id) => table.value?.querySelector<HTMLElement>(`[data-kv="${id}"]`)?.offsetHeight ?? 0,
    drop: move,
  })

  /** Moves a row by the arrow keys on its handle, which keeps the focus in its new place. */
  async function step(id: string, by: number) {
    const to = rows().findIndex((row) => row.id === id) + by
    if (to < 0 || to >= rows().length) return
    await move(id, to)
    await nextTick()
    table.value?.querySelector<HTMLElement>(`[data-kv="${id}"] .kv-grip`)?.focus()
  }

  const states = computed<RowState[]>(() =>
    rows().map((row, index) => {
      const settling = settle.value?.id === row.id
      const carried = !settling && drag.value?.idx === index
      const off = offsetOf(index, row.id)
      if (!settling && !carried && off === 0) return STILL
      return {
        class: {
          'row-settling': settling,
          'no-anim': settling && noAnim.value,
          'row-carried': carried,
          'row-shifted': !settling && !carried,
        },
        style: { '--row-off': `${off}px` },
      }
    })
  )

  return { press, step, states }
}
