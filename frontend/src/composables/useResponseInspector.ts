import { computed, nextTick, onBeforeUnmount, watch } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import type { RequestSource } from '../lib/requestSource'
import { prettyJson, prettyJsonText } from '../lib/json'
import { responseNodeActions, responseNodeSelected } from '../lib/intents'
import { useInspection } from './useInspection'
import type { useResponseView } from './useResponseView'

type ResponseView = ReturnType<typeof useResponseView>

/**
 * The inspector beside a response body: which JSON node is picked, its inline readings, and the
 * node bar's actions. A new response drops the selection and puts the view back on the root;
 * `onResponseChange` runs first, for whatever else the viewer keeps per response.
 */
export function useResponseInspector(opts: {
  record: () => RecordView
  pane: () => RequestSource | null
  view: ResponseView
  nodeBar: () => { openActions: (event?: MouseEvent) => void } | null | undefined
  onResponseChange: () => void
}) {
  const { activeTab, reader, jsonValue, selected, selectPath, collapseAll, keepReadingAvailable } = opts.view

  const inspectable = computed(() => activeTab.value === 'body' && reader.value !== 'raw')
  // The inspector reads the same JSON value as the tree, including how it resolves duplicate keys,
  // but parsed again from the text: the tree's value has already rounded a large integer.
  const body = computed(() =>
    inspectable.value ? prettyJsonText(opts.record().responseBody) ?? prettyJson(jsonValue.value) : ''
  )
  const inspection = useInspection(() => body.value)

  const node = computed(() => {
    if (!inspectable.value) return null
    const view = inspection.node.value
    return view?.path === '$' ? null : view
  })

  // The view stays on the same reading when the response changes. Its selection belongs to the old body.
  watch([() => opts.record().id, () => opts.record().responseBody, () => opts.record().contentType], () => {
    opts.onResponseChange()
    inspection.reset()
    selectPath('$')
    keepReadingAvailable()
  })

  async function pickNode(path: string, event?: MouseEvent) {
    if (!inspectable.value || !(await inspection.pickPath(path))) return
    const picked = inspection.node.value
    if (!picked) return
    selectPath(picked.path)
    if (event) {
      await nextTick()
      if (node.value === picked) opts.nodeBar()?.openActions(event)
    }
  }

  function collapseTree() {
    inspection.clearSelection()
    collapseAll()
  }

  watch(opts.pane, inspection.reset)
  watch([opts.pane, inspectable], () => {
    if (!inspectable.value) return
    if (selected.value !== '$' && inspection.node.value?.path !== selected.value) {
      void pickNode(selected.value)
    }
  }, { immediate: true })

  const showsTree = computed(() => activeTab.value === 'body' && reader.value === 'tree')
  // A pane change can reset the inspector in the same update as a response change.
  watch([opts.pane, () => opts.record().id, () => opts.record().responseBody, () => opts.record().contentType, showsTree], () => {
    if (showsTree.value) void inspection.loadInlineReadings()
  }, { immediate: true, flush: 'post' })

  responseNodeActions.on(() => opts.nodeBar()?.openActions())
  watch(() => !!node.value, (available) => {
    responseNodeSelected.value = available
  }, { immediate: true })
  onBeforeUnmount(() => (responseNodeSelected.value = false))

  return { inspection, inspectable, body, node, inlineReadings: inspection.inlineReadings, pickNode, collapseTree }
}
