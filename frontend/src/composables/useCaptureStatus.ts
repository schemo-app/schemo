import { computed } from 'vue'
import { t } from '../i18n'
import { useCaptureStore } from '../stores/capture'

/** What the browser capture is doing, in counts and in a line: the tabs open, the ones recording. */
export function useCaptureStatus() {
  const capture = useCaptureStore()

  const openTabs = computed(() => capture.tabList)
  const liveTabs = computed(() => openTabs.value.filter((tab) => !tab.paused))
  const recording = computed(() => capture.connected && capture.recording)

  const status = computed(() => {
    if (!capture.connected) return t('capture.notConnected')
    if (!openTabs.value.length) return t('extension.idle')
    if (!liveTabs.value.length) return t('capture.pausedAll')
    return t('capture.recordingTabs', { active: liveTabs.value.length, total: openTabs.value.length })
  })

  return { openTabs, liveTabs, recording, status }
}
