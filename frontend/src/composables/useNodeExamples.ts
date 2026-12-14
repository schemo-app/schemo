import { ref, watch, type Ref } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import type { ResponseExample } from '../../bindings/schemo/internal/domain'
import type { NodeEditor } from '../../bindings/schemo/internal/request'
import { Collections } from '../../bindings/schemo/internal/workspace'
import { callOrToast } from '../lib/calls'
import { FLUSH_MS } from './useDeferredWrite'

/** The saved examples of the node a request tab edits, written a pause after the last change. Kept
 *  in the content store: the response's "to examples" writes the same list, and a tab is not a
 *  component whose unmount would flush a deferred write. */
export function useNodeExamples(node: Ref<NodeEditor | null>) {
  const responses = ref<ResponseExample[]>([])
  let pending = false
  // A write that fires after the list was written finds nothing pending and does nothing.
  const writeLater = useDebounceFn(() => void flushExamples(), FLUSH_MS)

  async function flushExamples() {
    if (!pending) return
    pending = false
    const id = node.value?.node.id
    if (!id) return
    const saved = await callOrToast(
      Collections.SaveExamples(id, responses.value),
      'collections.saveFailed'
    )
    if (node.value?.node.id !== id) return
    if (saved) node.value = { ...node.value, node: saved }
    else pending = true
  }

  function saveExamples(list: ResponseExample[]) {
    responses.value = list
    pending = true
    void writeLater()
  }

  // What the tree answers while nobody is typing: the node is re-read on every open and save, and a
  // list mid-edit is the pane's own until it has been written.
  watch(
    node,
    (now) => {
      if (pending) return
      responses.value = now?.node.responses ?? []
    },
    { immediate: true }
  )

  return { responses, saveExamples, flushExamples }
}
