import { computed } from 'vue'
import { useCollectionsStore } from '../stores/collections'
import { acceptsDrop, dropPlace, returnPlace, standsAt, type TreeRow } from '../lib/treeRows'
import { useTreeDrag, type DropTarget } from './useTreeDrag'
import { useToast } from './useToast'
import { t } from '../i18n'

/**
 * Moving rows of the collection tree, by dragging or by the menu's "Move to". A move changes the
 * tree of everyone in the workspace, so each one is offered back straight away.
 */
export function useTreeMoves(opts: {
  /** The rows on screen, which a drag walks over. */
  visible: () => TreeRow[]
  /** Every row, folded or not, which "Move to" offers collections from. */
  all: () => TreeRow[]
  elementOf: (id: string) => HTMLElement | null
}) {
  const collections = useCollectionsStore()
  const toast = useToast()

  async function dropOn(dragged: TreeRow, target: DropTarget) {
    const place = dropPlace(collections.tree, opts.visible(), dragged, target)
    if (!place || standsAt(dragged, place)) return
    if (!(await collections.move(dragged.id, place.collectionId, place.position))) return
    const back = returnPlace(dragged, place)
    toast.show(t('collections.moved', { name: dragged.name || t('collections.unnamedRequest') }), 'info', {
      label: t('collections.undoMove'),
      run: () => void collections.move(dragged.id, back.collectionId, back.position),
    })
  }

  // The menu's "Move to" lands where a drag onto the collection would.
  function moveTo(row: TreeRow, targetId: string) {
    void dropOn(row, { id: targetId, zone: 'inside' })
  }

  const moveTargets = computed(() => opts.all().filter((row) => row.kind === 'collection'))

  const { drag, press, swallowClick } = useTreeDrag({
    rows: opts.visible,
    elementOf: opts.elementOf,
    accepts: (dragged, collectionId) => acceptsDrop(collections.tree, dragged, collectionId),
    open: (id) => {
      collections.expanded[id] = true
    },
    move: (dragged, target) => void dropOn(dragged, target),
  })

  // A drag ends with a click on the row it started from; that click is not a pick.
  function onClickCapture(e: MouseEvent) {
    if (!swallowClick()) return
    e.stopPropagation()
    e.preventDefault()
  }

  function dropClass(row: TreeRow): Record<string, boolean> {
    const target = drag.value?.target
    return {
      'drop-into': target?.id === row.id && target.zone === 'inside',
      'drop-before': target?.id === row.id && target.zone === 'before',
      'drop-after': target?.id === row.id && target.zone === 'after',
    }
  }

  return { drag, press, moveTo, moveTargets, onClickCapture, dropClass }
}
