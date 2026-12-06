import { computed, ref } from 'vue'
import type { RecordView } from '../lib/requestRecord'
import { useRecordsStore } from '../stores/records'
import { useCookiesStore } from '../stores/cookies'
import { runOrToast } from '../lib/calls'
import { touchedJar } from '../lib/responseCookies'
import { History } from '../../bindings/schemo/internal/request'

// The cookies a response wrote: undoing them reverts the jar and clears the record's claim, so the
// tab redraws what the record now says; the manager opens on the address the answer came from.
export function useResponseCookies(record: () => RecordView) {
  const records = useRecordsStore()
  const cookies = useCookiesStore()
  const undoing = ref(false)
  const touched = computed(() => touchedJar(record().cookieWrites))

  async function undo() {
    undoing.value = true
    const ok = await runOrToast(History.UndoCookieWrites(record().id), 'cookies.undoFailed')
    undoing.value = false
    if (ok) await records.refresh(record().id)
  }

  // The manager opens on the address this answer went to, not on the one it was last left on.
  function openManager() {
    void cookies.openManager(record().url)
  }

  return { touched, undoing, undo, openManager }
}
