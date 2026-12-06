import { computed } from 'vue'
import { groupLabel } from '../lib/recordTabs'
import { useCaptureStore } from '../stores/capture'
import { useRecordsStore } from '../stores/records'

/** The browser tab the history is narrowed to, when it is: its group, its name and the live tab. */
export function useHistorySession() {
  const records = useRecordsStore()
  const capture = useCaptureStore()

  const group = computed(() => {
    const session = records.sessionFilter
    return session ? capture.sessions.find((entry) => entry.key === session) : undefined
  })
  const title = computed(() => (group.value ? groupLabel(group.value) : ''))
  const tab = computed(() => group.value?.tab)

  return { group, title, tab }
}
