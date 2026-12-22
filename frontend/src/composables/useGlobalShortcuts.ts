import { useEventListener } from '@vueuse/core'
import { System } from '../../bindings/schemo/internal/app'
import { Updates } from '../../bindings/schemo/internal/desktop'
import { useCollectionsStore } from '../stores/collections'
import { useEnvironmentsStore } from '../stores/environments'
import { useSearchStore } from '../stores/search'
import { useTabsStore } from '../stores/tabs'
import { useTransferStore } from '../stores/transfer'
import { isCovered } from '../lib/layers'
import { useCommands } from './useCommands'
import { useSidebarToggle } from './useSidebarToggle'

/** The window-wide keys. They come from the registry, so a rebinding in the settings applies here. */
export function useGlobalShortcuts(): void {
  const search = useSearchStore()
  const tabs = useTabsStore()
  const environments = useEnvironmentsStore()
  const { matches } = useCommands()
  const { toggle: toggleSidebar } = useSidebarToggle()

  const actions: [command: string, run: () => void][] = [
    ['palette', () => search.openPalette()],
    ['history', () => void tabs.openHistory()],
    ['newTab', () => void tabs.newTab()],
    ['closeTab', () => tabs.activeId && void tabs.close(tabs.activeId)],
    ['reopenTab', () => tabs.reopenClosed()],
    ['closeOthers', () => tabs.activeId && void tabs.closeOthers(tabs.activeId)],
    ['settings', () => System.ShowSettings('')],
    ['sidebar', toggleSidebar],
    ['updates', () => Updates.RequestCheck()],
    ['environments', () => environments.sheetOpen || environments.openSheet()],
    // The key that the menu row wears does what the row does: a new collection, not the level the
    // window happens to be showing.
    ['import', () => useTransferStore().askImport()],
    ['export', () => useTransferStore().askExport(useCollectionsStore().collectionId ?? '')],
  ]

  useEventListener(window, 'keydown', (event: KeyboardEvent) => {
    const action = actions.find(([command]) => matches(command, event))
    if (!action) return
    event.preventDefault()
    if (!event.repeat && !isCovered()) action[1]()
  })
}
