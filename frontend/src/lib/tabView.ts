import { TabKind, type Draft, type Collection, type Record as RequestRecord, type Tab } from '../../bindings/schemo/internal/domain'
import { findCollection, findNode } from './collectionTree'
import { addressOf } from './address'
import { t } from '../i18n'
import { requestLabel } from './protocol'

/** What a tab draws: its name, the method it edits, and the mark that says what kind it is. All of
 *  it is read off what the window already holds — the strip stores none of it in Go. */
export interface TabView {
  title: string
  /** The address of a request without its scheme, or ''. */
  address: string
  method: string
  icon: 'Folder' | 'Globe' | 'Clock' | 'BookOpen' | 'Radio' | null
}

export function tabView(
  tab: Tab,
  what: {
    tree: Collection[]
    records: RequestRecord[]
    draft: Pick<Draft, 'method' | 'url' | 'protocol'> | null
  }
): TabView {
  switch (tab.kind) {
    case TabKind.TabKindCollections: {
      const at = findCollection(what.tree, tab.ref ?? null)
      return {
        title: at?.name ?? t('sidebar.collections'),
        address: '',
        method: '',
        icon: 'Folder',
      }
    }
    case TabKind.TabKindWelcome:
      return { title: t('welcome.tabTitle'), address: '', method: '', icon: 'BookOpen' }
    case TabKind.TabKindHistory:
      return { title: t('sidebar.history'), address: '', method: '', icon: 'Clock' }
    case TabKind.TabKindCapture:
      return { title: t('sidebar.capture'), address: '', method: '', icon: 'Globe' }
    case TabKind.TabKindPubs:
      return { title: t('sidebar.publications'), address: '', method: '', icon: 'Radio' }
    default: {
      // A request that lives in a collection is drawn under the name it is saved with; the address
      // is a draft's title, where there is no name yet.
      const node = tab.ref ? findNode(what.tree, tab.ref) : null
      if (node) {
        const address = addressOf(what.draft?.url ?? node.url ?? '')
        return {
          title: node.name || address || t('request.newRequestName'),
          address,
          method: requestLabel(what.draft ?? node),
          icon: null,
        }
      }
      if (what.draft) {
        const address = addressOf(what.draft.url)
        return {
          title: address || t('request.newRequestName'),
          address,
          method: requestLabel(what.draft),
          icon: null,
        }
      }
      const record = tab.record ? what.records.find((one) => one.id === tab.record) : undefined
      if (record) return { title: addressOf(record.url), address: addressOf(record.url), method: requestLabel(record), icon: null }
      return { title: t('request.newRequestName'), address: '', method: 'GET', icon: null }
    }
  }
}
