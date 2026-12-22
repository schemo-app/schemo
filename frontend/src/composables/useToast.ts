import { computed, ref, shallowRef } from 'vue'

/** A button in the toast, such as "Undo". */
export interface ToastAction {
  label: string
  run: () => void
}

const message = ref('')
// A confirmation draws a check, a warning a mark, and a plain note nothing.
const kind = ref<'info' | 'error' | 'plain'>('info')
const action = shallowRef<ToastAction | null>(null)
// A failure of the request on screen: it means nothing beside another one.
let ofTab = false
// A failure or an offer waits to be read; a confirmation leaves on its own.
const sticky = computed(() => kind.value === 'error' || action.value !== null)
let leaving: ReturnType<typeof setTimeout> | undefined

/** The one toast the window shows: a new one replaces the last. */
export function useToast() {
  function show(text: string, severity: 'info' | 'error' | 'plain' = 'info', act: ToastAction | null = null): void {
    clearTimeout(leaving)
    ofTab = false
    message.value = text
    kind.value = severity
    action.value = act
    if (!sticky.value) leaving = setTimeout(clear, 2400)
  }

  function clear(): void {
    clearTimeout(leaving)
    message.value = ''
    action.value = null
  }

  /** Shows a failure that goes away with the tab it is about. */
  function showInTab(text: string): void {
    show(text, 'error')
    ofTab = true
  }

  function leaveTab(): void {
    if (ofTab) clear()
  }

  /** Takes down a toast that still offers something, and leaves any other to be read. */
  function withdraw(): void {
    if (action.value) clear()
  }

  function runAction(): void {
    const act = action.value
    clear()
    act?.run()
  }

  return { message, kind, action, sticky, show, showInTab, leaveTab, clear, withdraw, runAction }
}
