import type { Tab } from '../../bindings/schemo/internal/domain'
import { TabKind } from '../../bindings/schemo/internal/domain'
import { tabView } from '../lib/tabView'
import { useCollectionsStore } from '../stores/collections'
import { contentOf } from '../stores/content'
import { useRecordsStore } from '../stores/records'

/** Reads a tab the way the strip shows it: its content, the request draft it edits when it edits
 *  one, and its view. A tab that was never shown has no draft yet; its record or kind stands in. */
export function useTabView() {
  const collections = useCollectionsStore()
  const records = useRecordsStore()

  return function describe(tab: Tab) {
    const instance = contentOf(tab.id)
    const draft =
      instance && instance.kind === TabKind.TabKindRequest
        ? { method: instance.draft.method.value, url: instance.draft.url.value, protocol: instance.draft.protocol.value }
        : null
    const view = tabView(tab, { tree: collections.tree, records: records.records, draft })
    return { instance, draft, view }
  }
}
