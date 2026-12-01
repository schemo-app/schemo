import { onScopeDispose, shallowRef, type ShallowRef } from 'vue'
import { CancelError, type CancellablePromise } from '@wailsio/runtime/cancellable'

/** A store's copy of what Go holds for the active workspace. Only the latest read lands, and a
 *  reset (a workspace switch) cancels every read and write still in flight. */
export function useWorkspaceSnapshot<T>(initial: T) {
  const state = shallowRef(initial) as ShallowRef<T>
  const loading = shallowRef(false)
  let lifetime = new AbortController()
  let latest = 0

  function take<R extends T>(call: CancellablePromise<R>): Promise<R>
  function take<R>(call: CancellablePromise<R>, select: (answer: R) => T): Promise<R>
  async function take<R>(call: CancellablePromise<R>, select?: (answer: R) => T): Promise<R> {
    const signal = lifetime.signal
    const turn = ++latest
    loading.value = true
    try {
      const answer = await call.cancelOn(signal)
      signal.throwIfAborted()
      if (turn === latest) state.value = select ? select(answer) : (answer as unknown as T)
      return answer
    } finally {
      if (turn === latest) loading.value = false
    }
  }

  // Go answered elsewhere: the value lands at once and outranks any read still on its way.
  function replace(value: T) {
    latest++
    state.value = value
    loading.value = false
  }

  function reset(value: T = initial) {
    lifetime.abort(new CancelError())
    lifetime = new AbortController()
    state.value = value
    loading.value = false
  }

  onScopeDispose(() => reset())
  return { state, loading, take, replace, reset, signal: () => lifetime.signal }
}
