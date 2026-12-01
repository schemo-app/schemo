import { ref } from 'vue'
import { failureMessage } from '../lib/calls'

// One line under the environment and variable sheets, shared by every table drawn in them.
const notice = ref('')

export function useSheetNotice() {
  function setNotice(message: string): void {
    notice.value = message
  }

  function clearNotice(): void {
    notice.value = ''
  }

  /** Runs a call and shows its refusal in the notice, so a failed control never looks inert. */
  async function withNotice(call: () => Promise<unknown>): Promise<boolean> {
    try {
      await call()
      clearNotice()
      return true
    } catch (error) {
      const said = failureMessage(error)
      if (said !== null) setNotice(said)
      return false
    }
  }

  return { notice, setNotice, clearNotice, withNotice }
}
