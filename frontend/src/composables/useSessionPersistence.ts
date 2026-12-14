import { onBeforeUnmount } from 'vue'
import { useEventListener } from '@vueuse/core'
import { Extension } from '../../bindings/schemo/internal/agent'
import { useRecordsStore } from '../stores/records'
import { useTabsStore } from '../stores/tabs'
import { useWorkspacesStore } from '../stores/workspaces'
import { flushAll } from '../stores/content'
import { enterWorkspace } from '../lib/switchWorkspace'
import { useSettings } from './useSettings'
import { useWailsEvent } from './useWailsEvent'

/** Loads the main window's session and hands over pending request edits when the window goes away. */
export function useSessionPersistence(): () => Promise<void> {
  const { settings, loadSettings, saveOrToast } = useSettings()

  // What is still being typed is handed to Go whenever the window may go away: blurred, hidden, closed.
  const handOver = () => {
    void flushAll()
  }
  useEventListener(window, 'blur', handOver)
  useEventListener(document, 'visibilitychange', handOver)
  onBeforeUnmount(handOver)

  // The extension may ask for a tab's history before the window is up. Loading the session resets the
  // history and its filters, so the tab is taken once that is over.
  let loaded = false
  async function openAskedTab() {
    if (!loaded) return
    const tab = await Extension.TakeTab().catch(() => 0)
    if (tab) useRecordsStore().openSession(String(tab))
  }
  useWailsEvent('open-tab', () => void openAskedTab())

  return async () => {
    await Promise.all([loadSettings(), useWorkspacesStore().load()])
    await enterWorkspace()
    const stored = settings.value
    if (stored && !stored.onboarding.seen) {
      await saveOrToast({ onboarding: { seen: true } })
      await useTabsStore().openWelcome()
    }
    loaded = true
    await openAskedTab()
  }
}
