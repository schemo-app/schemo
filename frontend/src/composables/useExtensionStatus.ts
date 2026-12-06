import { onMounted, ref } from 'vue'
import { Extension, type CaptureState } from '../../bindings/schemo/internal/agent'
import { useWailsEvent } from './useWailsEvent'

/** The browser extension as the settings window sees it: it asks once on open, and frames arrive
 *  only on change. The main window keeps its own copy in the capture store. */
export function useExtensionStatus() {
  const isConnected = ref(false)
  const browser = ref('')
  const version = ref('')
  const tabCount = ref(0)
  const isPaused = ref(false)

  function take(state: Partial<CaptureState> | null | undefined) {
    browser.value = state?.browser ?? ''
    version.value = state?.version ?? ''
    tabCount.value = state?.tabs ?? 0
    isPaused.value = state?.paused === true
  }

  onMounted(async () => {
    try {
      const status = await Extension.Status()
      isConnected.value = status?.connected === true
      take(status?.state)
    } catch {
      // Nothing to draw but "not connected", which is what the state starts as.
    }
  })

  useWailsEvent('capture-state', (event) => {
    isConnected.value = true
    take(event.data)
  })

  useWailsEvent('capture-disconnected', () => {
    isConnected.value = false
  })

  return { isConnected, browser, version, tabCount, isPaused }
}
