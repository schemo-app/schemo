import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import type { RequestSource } from '../lib/requestSource'
import { useCommands } from './useCommands'
import { useToast } from './useToast'
import { useLiveMessage } from './useLiveMessage'
import { pickOperation, registerRequestSender } from '../lib/intents'
import { describeFailure, formatNumber, t } from '../i18n'
import { protocolOf } from '../lib/protocol'

export function useRequestSend(source: RequestSource) {
  const toast = useToast()
  const { hint } = useCommands()

  const elapsed = ref(0)
  const count = () => (elapsed.value = Date.now() - source.startedAt)
  const ticker = useIntervalFn(count, 100, { immediate: false })

  watch(
    () => source.loading,
    (loading) => {
      ticker.pause()
      if (!loading) return
      count()
      ticker.resume()
    },
    // A tab turned back to finds its request already running.
    { immediate: true }
  )

  const protocol = computed(() => protocolOf(source.protocol))
  const message = useLiveMessage(source)
  // A connected WebSocket sends the composed message from the button that connected it; the log
  // has its own button to disconnect.
  const messaging = computed(() => !!protocol.value.stream?.outgoing && message.connected.value)
  const label = computed(() => {
    const { stream, send } = protocol.value
    if (source.stopping && stream) return t('request.protocol.stopping')
    if (!source.loading) return t(send)
    if (messaging.value) return t('request.send')
    return t(stream?.stop ?? 'common.cancel')
  })

  const key = computed(() =>
    source.loading && !messaging.value ? `${formatNumber(elapsed.value, 0)} ${t('units.ms')}` : hint('send')
  )

  const disabled = computed(() => {
    if (source.stopping) return true
    if (messaging.value) return !message.ready.value
    return source.loading ? !source.pendingSendId : !source.url.trim()
  })

  async function send() {
    if (disabled.value || source.loading) return
    const missingOperation = protocol.value.operationRequired?.(source.options)
    if (missingOperation) {
      void pickOperation.trigger()
      toast.showInTab(t(missingOperation))
      return
    }
    try {
      await source.send()
    } catch (error) {
      source.failSend()
      toast.showInTab(t('request.sendFailed', { error: describeFailure(error) }))
    }
  }

  /** What Enter and the shortcut do: they send, and pressed again while a request runs they leave it
   *  running. */
  function submit() {
    if (messaging.value && !disabled.value) void message.send()
    else void send()
  }

  /** What the button does: it says "Cancel" while a request runs, and cancels it. */
  function press() {
    if (disabled.value) return
    if (source.loading && !messaging.value) cancel()
    else submit()
  }

  function cancel() {
    if (source.loading && source.pendingSendId) void source.cancel()
  }

  // Asked for once the operation picker is there to be opened by a send that has no operation.
  let unregister = () => {}
  onMounted(() => {
    unregister = registerRequestSender((id) => {
      if (id === source.draftId) void send()
    })
  })
  onBeforeUnmount(() => unregister())

  return { label, key, disabled, messaging, submit, press, cancel }
}
