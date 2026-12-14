import { getCurrentScope } from 'vue'
import { tryOnScopeDispose, useDebounceFn } from '@vueuse/core'
import { Events } from '@wailsio/runtime'

export function useWailsEvent<E extends Events.WailsEventName>(
  name: E,
  handler: Events.WailsEventCallback<E>
): () => void {
  const off = Events.On(name, handler)
  // A composable's subscription dies with its scope; one made at a module's top level has none and
  // lives as long as the window, which is what a state every window shares wants.
  if (getCurrentScope()) tryOnScopeDispose(off)
  return off
}

/** Calls `reread` when Go announces a change to any of `kinds`, in the open workspace for what belongs
 *  to one. A sync commits page after page, so the news is read at most twice a second. */
export function useChangedEvent(
  kinds: readonly string[],
  reread: () => unknown,
  openWorkspace: () => string = () => ''
): void {
  const changed = useDebounceFn(reread, 30, { maxWait: 500 })
  useWailsEvent('changed', ({ data }) => {
    if (!kinds.includes(data.kind)) return
    const open = openWorkspace()
    if (!data.workspace || !open || data.workspace === open) void changed()
  })
}
