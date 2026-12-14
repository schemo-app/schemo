import type { Tab } from '../../bindings/schemo/internal/domain'
import { tabView } from '../lib/tabView'
import { useCollectionsStore } from '../stores/collections'
import { requestOf } from '../stores/content'
import { useRecordsStore } from '../stores/records'

/** Reads a tab the way the strip shows it: the request it holds when it holds one, the draft that
 *  request edits, and its view. A tab that was never shown has no draft yet; its record or kind stands in. */
export function useTabView() {
  const collections = useCollectionsStore()
  const records = useRecordsStore()

  return function describe(tab: Tab) {
    const request = requestOf(tab.id)
    const draft = request
      ? { method: request.draft.method.value, url: request.draft.url.value, protocol: request.draft.protocol.value }
      : null
    const view = tabView(tab, { tree: collections.tree, records: records.records, draft })
    return { request, draft, view }
  }
}
